package rest

import (
	"strings"

	"fotstat/controllers"
)

// 컨트롤러 오류 응답은 클라이언트가 이미 읽고 있는 세 가지 모양을 그대로 쓴다.
//   - c.Error(err)                → code:"error", message:"<문자열>" (권한·검증 실패)
//   - setRuleError(c, err)        → code:"error", error:"<문자열>"   (부상 기간 입력 차단)
//   - 저장 실패(생성 코드 모양)  → code:"error", error:<err 값>     (setSaveError 의 기본 경로)

// setRuleError 는 업무 규칙 위반(부상 기간의 기록·참석 입력)을 응답에 싣는다.
func setRuleError(c *controllers.Controller, err error) {
	c.Set("code", "error")
	c.Set("error", err.Error())
}

// setSaveError 는 UPDATE 실패를 응답에 싣는다. UNIQUE 충돌(Duplicate entry)이면 원본 DB
// 에러(제약명 등)를 노출하지 않고 dupMessage 를 준다.
func setSaveError(c *controllers.Controller, err error, dupMessage string) {
	c.Set("code", "error")
	if strings.Contains(err.Error(), "Duplicate entry") {
		c.Set("error", dupMessage)
	} else {
		c.Set("error", err)
	}
}
