package router

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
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
	synctest.Test(t, func(t *testing.T) {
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
		// 열 개 모두 받기를 기다리는 상태(하나는 받는 중, 나머지는 그 결과를 기다림)가 될 때까지
		synctest.Wait()
		close(release)
		wg.Wait()
		if got := calls.Load(); got != 1 {
			t.Fatalf("fetch calls = %d, want 1", got)
		}
	})
}

func TestAppleKeysWaitersGetErrorWithoutCache(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		stubAppleKeys(t, func(int32) (*appleJWKSet, error) {
			<-release
			return nil, errors.New("apple down")
		})
		store := &appleKeyStore{}

		errs := make(chan error, 5)
		for i := 0; i < 5; i++ {
			go func() {
				_, err := store.get(false)
				errs <- err
			}()
		}
		synctest.Wait()
		close(release)
		for i := 0; i < 5; i++ {
			if err := <-errs; err == nil {
				t.Fatal("every waiter must get the error when there is no cached key set")
			}
		}
	})
}

func TestAppleKeysRejectEmptySet(t *testing.T) {
	stubAppleKeys(t, func(int32) (*appleJWKSet, error) { return nil, nil })
	if _, err := (&appleKeyStore{}).get(false); err == nil {
		t.Fatal("nil key set must be an error")
	}
}

func TestRSAPublicKeyRejectsBadKeys(t *testing.T) {
	if _, err := rsaPublicKey(appleJWK{Kty: "EC", N: "AQAB", E: "AQAB"}); err == nil {
		t.Error("non-RSA key must fail")
	}
	if _, err := rsaPublicKey(appleJWK{Kty: "RSA", N: "AQAB", E: "AQIDBAUGBwgJ"}); err == nil {
		t.Error("oversized exponent must fail")
	}
}

func TestAppleBoolAcceptsStringAndBool(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"email_verified":true}`:    true,
		`{"email_verified":"true"}`:  true,
		`{"email_verified":false}`:   false,
		`{"email_verified":"false"}`: false,
		`{}`:                         false,
	} {
		var c appleClaims
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if bool(c.EmailVerified) != want {
			t.Errorf("%s: got %v want %v", raw, c.EmailVerified, want)
		}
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
