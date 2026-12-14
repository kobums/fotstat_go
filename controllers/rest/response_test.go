package rest

import (
	"encoding/json"
	"errors"
	"testing"

	"fotstat/controllers"
)

func resultJSON(t *testing.T, c *controllers.Controller) string {
	t.Helper()
	b, err := json.Marshal(c.Result)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newTestController() *controllers.Controller {
	return &controllers.Controller{Result: map[string]interface{}{"code": "ok"}}
}

func TestSetRuleError(t *testing.T) {
	c := newTestController()
	setRuleError(c, errors.New("injured player cannot be recorded for this match"))
	if got, want := resultJSON(t, c), `{"code":"error","error":"injured player cannot be recorded for this match"}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestSetSaveError(t *testing.T) {
	c := newTestController()
	setSaveError(c, errors.New("Error 1062 (23000): Duplicate entry '1-2' for key 'uq_record_quarter_player'"), "record already exists")
	if got, want := resultJSON(t, c), `{"code":"error","error":"record already exists"}`; got != want {
		t.Errorf("duplicate: got %s, want %s", got, want)
	}

	// 그 밖의 오류는 생성 코드와 같이 err 값을 그대로 싣는다.
	c = newTestController()
	err := errors.New("Connection Error")
	setSaveError(c, err, "record already exists")
	if c.Result["code"] != "error" || c.Result["error"] != err {
		t.Errorf("other: %+v", c.Result)
	}
}

func TestTeamDuration(t *testing.T) {
	cases := []struct{ in, fallback, want int }{
		{0, defaultTeamDuration, 45},
		{-5, defaultTeamDuration, 45},
		{0, 30, 30},
		{60, 30, 60},
		{120, 30, 120},
		{121, 30, 120},
	}
	for _, c := range cases {
		if got := teamDuration(c.in, c.fallback); got != c.want {
			t.Errorf("teamDuration(%d, %d) = %d, want %d", c.in, c.fallback, got, c.want)
		}
	}
}
