package router

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// 테스트용 키(값은 아무 base64url 이면 된다).
func testKeySet(kids ...string) *appleJWKSet {
	set := &appleJWKSet{}
	for _, kid := range kids {
		set.Keys = append(set.Keys, appleJWK{Kty: "RSA", Kid: kid, N: "AQAB", E: "AQAB"})
	}
	return set
}

// fetchAppleKeys 를 바꿔 끼우고 호출 횟수를 센다.
func stubAppleKeys(t *testing.T, fn func(n int32) (*appleJWKSet, error)) *atomic.Int32 {
	t.Helper()
	var calls atomic.Int32
	orig := fetchAppleKeys
	fetchAppleKeys = func() (*appleJWKSet, error) { return fn(calls.Add(1)) }
	t.Cleanup(func() { fetchAppleKeys = orig })
	return &calls
}

func TestAppleKeysRefetchOnUnknownKid(t *testing.T) {
	calls := stubAppleKeys(t, func(n int32) (*appleJWKSet, error) {
		if n == 1 {
			return testKeySet("old"), nil
		}
		return testKeySet("old", "new"), nil // Apple 이 키를 바꿨다
	})
	store := &appleKeyStore{}

	if _, err := store.publicKey("old"); err != nil {
		t.Fatal(err)
	}
	// 캐시가 살아 있어도 모르는 kid 면 다시 받는다. 다만 최소 간격 안이면 받지 않으므로 시각을 당긴다.
	store.attemptedAt = time.Now().Add(-2 * appleKeysMinRefetch)
	if _, err := store.publicKey("new"); err != nil {
		t.Fatalf("new kid after rotation: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("fetch calls = %d, want 2", got)
	}
}

func TestAppleKeysUnknownKidRefetchIsRateLimited(t *testing.T) {
	calls := stubAppleKeys(t, func(int32) (*appleJWKSet, error) { return testKeySet("k1"), nil })
	store := &appleKeyStore{}

	for i := 0; i < 5; i++ {
		if _, err := store.publicKey("bogus"); err == nil {
			t.Fatal("unknown kid must fail")
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("fetch calls = %d, want 1 (refetch within the minimum interval must be skipped)", got)
	}
}

func TestAppleKeysFallBackToCacheOnFailure(t *testing.T) {
	calls := stubAppleKeys(t, func(n int32) (*appleJWKSet, error) {
		if n == 1 {
			return testKeySet("k1"), nil
		}
		return nil, errors.New("apple down")
	})
	store := &appleKeyStore{}
	if _, err := store.get(false); err != nil {
		t.Fatal(err)
	}
	// 만료돼서 다시 받다가 실패해도 이전 목록을 쓴다.
	store.fetchedAt = time.Now().Add(-2 * appleKeysTTL)
	store.attemptedAt = store.fetchedAt
	keys, err := store.get(false)
	if err != nil || findAppleKey(keys, "k1") == nil {
		t.Fatalf("expected cached keys, got %v, %v", keys, err)
	}
	// 실패한 직후에는 최소 간격 동안 다시 받지 않는다.
	if _, err := store.get(false); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("fetch calls = %d, want 2", got)
	}
}

func TestAppleKeysConcurrentFetchOnce(t *testing.T) {
	release := make(chan struct{})
	calls := stubAppleKeys(t, func(int32) (*appleJWKSet, error) {
		<-release
		return testKeySet("k1"), nil
	})
	store := &appleKeyStore{}

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := store.get(false); err != nil {
				t.Error(err)
			}
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if got := calls.Load(); got != 1 {
		t.Fatalf("fetch calls = %d, want 1", got)
	}
}

func TestFetchAppleKeysChecksStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	orig := appleKeysURL
	appleKeysURL = srv.URL
	t.Cleanup(func() { appleKeysURL = orig })

	if _, err := fetchAppleKeys(); err == nil {
		t.Fatal("non-200 response must be an error")
	}
}
