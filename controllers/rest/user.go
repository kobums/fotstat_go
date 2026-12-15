package rest


import (
	"errors"
	"fotstat/controllers"
	"fotstat/global/jwt"
	"fotstat/global/log"
	"fotstat/models"

    "strings"
)

type UserController struct {
	controllers.Controller
}

// checkSignupEmail 은 가입 시 이메일 형식이 맞지 않거나(models.IsValidAccountEmail),
// 이미 사용 중이면 에러를 돌려준다.
func checkSignupEmail(c *UserController, email string) error {
    email = strings.TrimSpace(email)
    if !models.IsValidAccountEmail(email) {
        return errors.New("invalid email")
    }
    if models.FindUserByEmail(c.NewConnection(), email) != nil {
        return errors.New("email already in use")
    }
    return nil
}

var (
    errCredentialChange   = errors.New("email and password cannot be changed here")
    errNameRequired       = errors.New("name is required")
    errNameTooLong        = errors.New("name is too long")
    errUpdateFailed       = errors.New("update failed")
    errPasswordRequired   = errors.New("password is required")
    errPasswordHashFailed = errors.New("password hash failed")
)

// checkPassword 는 DB 를 보지 않고 할 수 있는 비밀번호 검사다. 비었거나
// bcrypt 상한(jwt.MaxPasswordBytes)을 넘으면 에러를 돌려준다.
func checkPassword(plain string) error {
    if plain == "" {
        return errPasswordRequired
    }
    if len(plain) > jwt.MaxPasswordBytes {
        return jwt.ErrPasswordTooLong
    }
    return nil
}

// hashPassword 는 비밀번호를 bcrypt 로 해시한다. 상한을 넘으면 jwt.ErrPasswordTooLong 을,
// 그 밖의 실패는 원인을 로그로 남기고 errPasswordHashFailed 를 돌려준다.
// 오류가 나면 호출부는 저장을 멈춰야 한다. 원문이 DB 에 들어가면 안 된다.
func hashPassword(plain string) (string, error) {
    hashed, err := jwt.GeneratePasswd(plain)
    if errors.Is(err, jwt.ErrPasswordTooLong) {
        return "", err
    }
    if err != nil {
        log.Error().Str("error", err.Error()).Msg("hash password")
        return "", errPasswordHashFailed
    }
    return hashed, nil
}

// prepareSignup 은 가입(Insert·Insertbatch) 입력을 정리·검증하고 비밀번호를 해시한다.
// id 지정 삽입을 막는다. 비밀번호를 먼저 검사해 잘못된 입력으로 DB 를 조회하지 않게 하고,
// 이메일은 앞뒤 공백을 뗀 뒤 checkSignupEmail 로 검사한다. 해시에 실패하면 가입을 거절한다.
func prepareSignup(c *UserController, item *models.UserUpdate) error {
    item.Id = 0
    item.Email = strings.TrimSpace(item.Email)
    if err := checkPassword(item.Password); err != nil {
        return err
    }
    if err := checkSignupEmail(c, item.Email); err != nil {
        return err
    }
    hashed, err := hashPassword(item.Password)
    if err != nil {
        return err
    }
    item.Password = hashed
    return nil
}

func (c *UserController) Read(id int64) {

    // 본인 계정만 조회 가능 — 타인 이메일/비밀번호 해시 노출 차단
    user := requestUser(&c.Controller)
    if user == nil || user.Id != id {
        c.Error(errForbidden)
        return
    }

	conn := c.NewConnection()

	manager := models.NewUserManager(conn)
	item := manager.Get(id)

    if item != nil {
        item.Password = ""   // 해시라도 응답에 노출하지 않는다
    }

    c.Set("item", item)
}

func (c *UserController) Index(page int, pagesize int) {
    
    
	conn := c.NewConnection()

	manager := models.NewUserManager(conn)

    var args []interface{}

    // 본인 계정으로 강제 스코프. password LIKE 검색 파라미터는 오라클로 악용될 수 있어 제거
    user := requestUser(&c.Controller)
    if user == nil {
        c.Error(errForbidden)
        return
    }
    args = append(args, ownUserScope(user))

    _email := c.Get("email")
    if _email != "" {
        args = append(args, models.Where{Column:"email", Value:_email, Compare:"like"})
    }
    _name := c.Get("name")
    if _name != "" {
        args = append(args, models.Where{Column:"name", Value:_name, Compare:"="})

    }
    _startcreateddate := c.Get("startcreateddate")
    _endcreateddate := c.Get("endcreateddate")
    if _startcreateddate != "" && _endcreateddate != "" {        
        var v [2]string
        v[0] = _startcreateddate
        v[1] = _endcreateddate  
        args = append(args, models.Where{Column:"createddate", Value:v, Compare:"between"})    
    } else if  _startcreateddate != "" {          
        args = append(args, models.Where{Column:"createddate", Value:_startcreateddate, Compare:">="})
    } else if  _endcreateddate != "" {          
        args = append(args, models.Where{Column:"createddate", Value:_endcreateddate, Compare:"<="})            
    }
    _startupdateddate := c.Get("startupdateddate")
    _endupdateddate := c.Get("endupdateddate")
    if _startupdateddate != "" && _endupdateddate != "" {        
        var v [2]string
        v[0] = _startupdateddate
        v[1] = _endupdateddate  
        args = append(args, models.Where{Column:"updateddate", Value:v, Compare:"between"})    
    } else if  _startupdateddate != "" {          
        args = append(args, models.Where{Column:"updateddate", Value:_startupdateddate, Compare:">="})
    } else if  _endupdateddate != "" {          
        args = append(args, models.Where{Column:"updateddate", Value:_endupdateddate, Compare:"<="})            
    }
    

    
    
    if page != 0 && pagesize != 0 {
        args = append(args, models.Paging(page, pagesize))
    }
    
    orderby := c.Get("orderby")
    if orderby == "" {
        if page != 0 && pagesize != 0 {
            orderby = "id desc"
            args = append(args, models.Ordering(orderby))
        }
    } else {
        orderbys := strings.Split(orderby, ",")

        str := ""
        for i, v := range orderbys {
            if i == 0 {
                str += v
            } else {
                if strings.Contains(v, "_") {                   
                    str += ", " + strings.Trim(v, " ")
                } else {
                    str += ", u_" + strings.Trim(v, " ")                
                }
            }
        }
        
        args = append(args, models.Ordering(str))
    }
    
	items := manager.Find(args)
    for i := range items {
        items[i].Password = ""   // 해시라도 응답에 노출하지 않는다
    }
	c.Set("items", items)

    if page == 1 {
       total := manager.Count(args)
	   c.Set("total", total)
    }
}

func (c *UserController) Count() {


	conn := c.NewConnection()

	manager := models.NewUserManager(conn)

    var args []interface{}

    // 본인 계정으로 강제 스코프 (Index 와 동일)
    user := requestUser(&c.Controller)
    if user == nil {
        c.Error(errForbidden)
        return
    }
    args = append(args, ownUserScope(user))

    _email := c.Get("email")
    if _email != "" {
        args = append(args, models.Where{Column:"email", Value:_email, Compare:"like"})

    }
    _name := c.Get("name")
    if _name != "" {
        args = append(args, models.Where{Column:"name", Value:_name, Compare:"="})


    }
    _startcreateddate := c.Get("startcreateddate")
    _endcreateddate := c.Get("endcreateddate")

    if _startcreateddate != "" && _endcreateddate != "" {        
        var v [2]string
        v[0] = _startcreateddate
        v[1] = _endcreateddate  
        args = append(args, models.Where{Column:"createddate", Value:v, Compare:"between"})    
    } else if  _startcreateddate != "" {          
        args = append(args, models.Where{Column:"createddate", Value:_startcreateddate, Compare:">="})
    } else if  _endcreateddate != "" {          
        args = append(args, models.Where{Column:"createddate", Value:_endcreateddate, Compare:"<="})            
    }
    _startupdateddate := c.Get("startupdateddate")
    _endupdateddate := c.Get("endupdateddate")

    if _startupdateddate != "" && _endupdateddate != "" {        
        var v [2]string
        v[0] = _startupdateddate
        v[1] = _endupdateddate  
        args = append(args, models.Where{Column:"updateddate", Value:v, Compare:"between"})    
    } else if  _startupdateddate != "" {          
        args = append(args, models.Where{Column:"updateddate", Value:_startupdateddate, Compare:">="})
    } else if  _endupdateddate != "" {          
        args = append(args, models.Where{Column:"updateddate", Value:_endupdateddate, Compare:"<="})            
    }
    
    
    
    
    total := manager.Count(args)
	c.Set("total", total)
}

func (c *UserController) Insert(item *models.UserUpdate) {

    // 비로그인으로도 호출되는 가입 경로 — id 지정 삽입과 이메일 중복 가입을 막는다
    if err := prepareSignup(c, item); err != nil {
        c.Error(err)
        return
    }


	conn := c.NewConnection()
    
	manager := models.NewUserManager(conn)
	err := manager.Insert(item)
    if err != nil {
        c.Set("code", "error")    
        c.Set("error", err)
        return
    }

    id := manager.GetIdentity()
    c.Result["id"] = id
    item.Id = id
}

func (c *UserController) Insertbatch(item *[]models.UserUpdate) {  
    if item == nil || len(*item) == 0 {
        return
    }

    rows := len(*item)
    
    
    
	conn := c.NewConnection()
    
	manager := models.NewUserManager(conn)

    for i := 0; i < rows; i++ {

        if err := prepareSignup(c, &((*item)[i])); err != nil {
            c.Error(err)
            return
        }

	    err := manager.Insert(&((*item)[i]))
        if err != nil {
            c.Set("code", "error")    
            c.Set("error", err)
            return
        }
    }
}

func (c *UserController) Update(item *models.UserUpdate) {

    // 본인 계정만 수정 가능
    user := requestUser(&c.Controller)
    if user == nil || user.Id != item.Id {
        c.Error(errForbidden)
        return
    }

	conn := c.NewConnection()
	manager := models.NewUserManager(conn)

    current := manager.Get(item.Id)
    if current == nil {
        c.Error(errForbidden)
        return
    }
    name, err := checkUserUpdate(current.Email, item)
    if err != nil {
        c.Error(err)
        return
    }
    // manager.Update 는 모든 컬럼을 덮어쓰고 수정일까지 비우므로 쓰지 않는다. 이름 한 칸만 바꾼다.
    if err := manager.UpdateName(name, item.Id); err != nil {
        log.Error().Str("error", err.Error()).Msg("user update: name")
        c.Error(errUpdateFailed)
        return
    }
}

// checkUserUpdate 는 PUT /api/user 입력을 검사하고 저장할 이름을 돌려준다. 이 경로는 이름만 바꾼다.
// 비밀번호·이메일은 바꾸지 않는다. 현재 비밀번호 확인도, 바꾼 뒤 refresh token 폐기도 없어서
// access 토큰 하나만 새도 계정을 영구히 가져갈 수 있기 때문이다. 웹·iOS 모두 이 경로를 쓰지 않는다.
// 바꾸는 기능이 생기면 현재 비밀번호 확인과 토큰 폐기를 갖춘 전용 경로로 만든다.
// 이메일은 비우거나 현재 값(정렬처럼 대소문자 무시)을 보내면 받아들이고 바꾸지 않는다.
func checkUserUpdate(currentEmail string, item *models.UserUpdate) (string, error) {
    if item.Password != "" {
        return "", errCredentialChange
    }
    if email := strings.TrimSpace(item.Email); email != "" && !strings.EqualFold(email, currentEmail) {
        return "", errCredentialChange
    }
    name := strings.TrimSpace(item.Name)
    if name == "" {
        return "", errNameRequired
    }
    if !models.IsValidUserName(name) {
        return "", errNameTooLong
    }
    return name, nil
}

func (c *UserController) Delete(item *models.User) {

    // 본인 계정만 삭제 가능 (정식 탈퇴 흐름은 /api/account 라우트 사용)
    user := requestUser(&c.Controller)
    if user == nil || user.Id != item.Id {
        c.Error(errForbidden)
        return
    }

    conn := c.NewConnection()

	manager := models.NewUserManager(conn)


	err := manager.Delete(item.Id)
    if err != nil {
        c.Set("code", "error")    
        c.Set("error", err)
    }
}

func (c *UserController) Deletebatch(item *[]models.User) {
    
    
    conn := c.NewConnection()

	manager := models.NewUserManager(conn)

    // 본인 계정만 삭제 가능
    user := requestUser(&c.Controller)
    for _, v := range *item {
        if user == nil || user.Id != v.Id {
            c.Error(errForbidden)
            return
        }
    }

    for _, v := range *item {


	    err := manager.Delete(v.Id)
        if err != nil {
            c.Set("code", "error")    
            c.Set("error", err)
            return
        }
    }
}


