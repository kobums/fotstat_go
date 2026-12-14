package rest

import (
	"testing"

	"fotstat/models"
)

// 소유 스코프는 예전(fmt.Sprintf 로 사용자 id 를 붙이던 때)과 같은 SQL 에 id 만 ? 로 바인딩한다.
func TestOwnScopes(t *testing.T) {
	user := &models.User{Id: 42}
	cases := []struct {
		name  string
		scope models.Custom
		query string
	}{
		{"team", ownTeamScope(user), "t_user = ?"},
		{"player", ownPlayerScope(user), "p_team in (select t_id from team_tb where t_user = ?)"},
		{"match", ownMatchScope(user), "m_team in (select t_id from team_tb where t_user = ?)"},
		{"quarter", ownQuarterScope(user), "q_match in (select m_id from match_tb join team_tb on m_team = t_id where t_user = ?)"},
		{"record", ownRecordScope(user), "r_quarter in (select q_id from quarter_tb join match_tb on q_match = m_id join team_tb on m_team = t_id where t_user = ?)"},
		{"user", ownUserScope(user), "u_id = ?"},
		{"injury", ownInjuryScope(user), "i_player in (select p_id from player_tb join team_tb on p_team = t_id where t_user = ?)"},
		{"inbody", ownInbodyScope(user), "ib_player in (select p_id from player_tb join team_tb on p_team = t_id where t_user = ?)"},
		{"training", ownTrainingScope(user), "tr_team in (select t_id from team_tb where t_user = ?)"},
		{"attendance", ownAttendanceScope(user), "a_training in (select tr_id from training_tb join team_tb on tr_team = t_id where t_user = ?)"},
	}
	for _, c := range cases {
		if c.scope.Query != c.query {
			t.Errorf("%s: query = %q, want %q", c.name, c.scope.Query, c.query)
		}
		if len(c.scope.Params) != 1 || c.scope.Params[0] != int64(42) {
			t.Errorf("%s: params = %v, want [42]", c.name, c.scope.Params)
		}
	}
}

func TestTeamFilters(t *testing.T) {
	p := teamPlayerFilter("i_player", 7)
	if p.Query != "i_player in (select p_id from player_tb where p_team = ?)" || len(p.Params) != 1 || p.Params[0] != 7 {
		t.Errorf("teamPlayerFilter = %+v", p)
	}
	tr := teamTrainingFilter("a_training", 7)
	if tr.Query != "a_training in (select tr_id from training_tb where tr_team = ?)" || len(tr.Params) != 1 || tr.Params[0] != 7 {
		t.Errorf("teamTrainingFilter = %+v", tr)
	}
}
