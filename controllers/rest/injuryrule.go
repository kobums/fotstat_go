package rest

// 부상 기간 규칙. 발생일 당일은 부상 전으로 본다(경기·훈련 중 부상 = 그날까지는 뛴 것).
// 발생일 다음 날부터 복귀일 당일까지, 복귀일이 비었으면(아직 부상 중) 계속 부상 기간이다.
// 기록·참석 입력 차단(playerInjuredOn, DB 조회)과 결장 집계(injuryCoversMatch, 메모리 판정)가
// 같은 규칙을 쓴다. 웹 lib/injury.ts 의 injuryCoversMatch / absentGamesFor 와도 같다.

import "fotstat/models"

// playerInjuredOn 은 선수가 그 날짜(DATETIME 이면 날짜 부분)에 부상 기간 중인지 DB 로 확인한다.
// injury 날짜 컬럼은 DATE 라서 날짜 부분만 비교한다.
func playerInjuredOn(conn *models.Connection, player int, date string) bool {
	d := day(date)
	return models.NewInjuryManager(conn).Count([]interface{}{
		models.Where{Column: "player", Value: player, Compare: "="},
		models.Custom{Query: "i_startdate < ?", Params: []interface{}{d}},
		models.Custom{Query: "(i_returndate is null or i_returndate >= ?)", Params: []interface{}{d}},
	}) > 0
}

// absentGames 는 부상 기간에 걸친(오늘까지 열린) 팀 경기 수를 센다.
func absentGames(spells []models.Injury, matches []models.Match, today string) int {
	if len(spells) == 0 {
		return 0
	}
	cnt := 0
	for _, m := range matches {
		d := day(m.Matchdate)
		if d == "" || d > today {
			continue // 아직 열리지 않은 경기는 결장 아님
		}
		for _, inj := range spells {
			if injuryCoversMatch(inj, m.Matchdate) {
				cnt++
				break
			}
		}
	}
	return cnt
}

// injuryCoversMatch 는 그 경기일이 부상 기간 안인지 본다. 복귀일 빈값("") = 아직 부상 중.
func injuryCoversMatch(inj models.Injury, matchdate string) bool {
	start := day(inj.Startdate)
	if start == "" {
		return false
	}
	d := day(matchdate)
	if d == "" || d <= start {
		return false
	}
	end := day(inj.Returndate)
	return end == "" || d <= end
}
