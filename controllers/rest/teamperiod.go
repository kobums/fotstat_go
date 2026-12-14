package rest

// 팀·기간 집계 공용 조회. 경기기록표(report.go)와 선수 상세 통계(playerstats.go)가
// 같은 원본(선수단, 기간 내 경기 → 쿼터 → 기록, 선수단 부상 이력)을 같은 규칙으로 읽는다.

import "fotstat/models"

// teamPeriod 는 한 팀의 기간 집계 원본 묶음.
type teamPeriod struct {
	players  []models.Player
	matches  []models.Match   // 기간 내 팀 경기
	quarters []models.Quarter // 그 경기들의 쿼터
	records  []models.Record  // 그 쿼터들의 기록
	injuries []models.Injury  // 팀 전 선수의 전체 부상 이력(기간 무관)
}

// loadTeamPeriod 는 팀·기간(start/end 는 "YYYY-MM-DD" 또는 "")의 집계 원본을 읽는다.
// 상위 목록이 비면 하위 조회는 하지 않는다.
func loadTeamPeriod(conn *models.Connection, teamId int, start, end string) teamPeriod {
	var tp teamPeriod

	tp.players = models.NewPlayerManager(conn).Find([]interface{}{
		models.Where{Column: "team", Value: teamId, Compare: "="},
	})

	tp.matches = models.NewMatchManager(conn).Find(append(
		[]interface{}{models.Where{Column: "team", Value: teamId, Compare: "="}},
		dateRangeArgs("matchdate", start, end)...,
	))
	if matchIds := idList(tp.matches, func(m models.Match) int64 { return m.Id }); len(matchIds) > 0 {
		tp.quarters = models.NewQuarterManager(conn).Find([]interface{}{
			models.Where{Column: "match", Value: matchIds, Compare: "in"},
		})
	}
	if quarterIds := idList(tp.quarters, func(q models.Quarter) int64 { return q.Id }); len(quarterIds) > 0 {
		tp.records = models.NewRecordManager(conn).Find([]interface{}{
			models.Where{Column: "quarter", Value: quarterIds, Compare: "in"},
		})
	}

	if playerIds := idList(tp.players, func(p models.Player) int64 { return p.Id }); len(playerIds) > 0 {
		tp.injuries = models.NewInjuryManager(conn).Find([]interface{}{
			models.Where{Column: "player", Value: playerIds, Compare: "in"},
		})
	}
	return tp
}

// idList 는 Where{Compare: "in"} 에 넣을 id 목록을 만든다.
func idList[T any](items []T, id func(T) int64) []int {
	ids := make([]int, 0, len(items))
	for _, item := range items {
		ids = append(ids, int(id(item)))
	}
	return ids
}

// dateRangeArgs 는 datetime 컬럼에 대한 포함 범위 조건(시작일 00:00:00 ~ 종료일 23:59:59).
func dateRangeArgs(column, start, end string) []interface{} {
	switch {
	case start != "" && end != "":
		return []interface{}{models.Where{
			Column: column, Value: [2]string{start + " 00:00:00", end + " 23:59:59"}, Compare: "between",
		}}
	case start != "":
		return []interface{}{models.Where{Column: column, Value: start + " 00:00:00", Compare: ">="}}
	case end != "":
		return []interface{}{models.Where{Column: column, Value: end + " 23:59:59", Compare: "<="}}
	}
	return nil
}

// groupInjuriesByPlayer 는 부상 이력을 선수 id 별로 나눈다.
func groupInjuriesByPlayer(injuries []models.Injury) map[int][]models.Injury {
	byPlayer := make(map[int][]models.Injury)
	for _, inj := range injuries {
		byPlayer[inj.Player] = append(byPlayer[inj.Player], inj)
	}
	return byPlayer
}

// day 는 DATE/DATETIME 문자열의 날짜 부분("YYYY-MM-DD")만 돌려준다.
func day(date string) string {
	if len(date) >= 10 {
		return date[:10]
	}
	return date
}
