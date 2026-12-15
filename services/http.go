package services

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path"
	"strings"
	"syscall"
	"time"

	"fotstat/global"
	"fotstat/global/config"
	"fotstat/global/log"
	"fotstat/models"
	"fotstat/router"

	"github.com/gofiber/contrib/fiberzerolog"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/compress"
	"github.com/gofiber/fiber/v2/middleware/cors"
)

// 끝낼 때 처리 중인 요청을 기다리는 최대 시간
const shutdownTimeout = 30 * time.Second

func Http() {
	log.Info().Str("service", "HTTP").Msg("Start Service")

	app := fiber.New(fiber.Config{
		BodyLimit:             500 * 1024 * 1024,
		Prefork:               false,
		CaseSensitive:         true,
		StrictRouting:         true,
		DisableStartupMessage: true,
		JSONEncoder:           json.Marshal,
		JSONDecoder:           json.Unmarshal,
	})

	sites := strings.Join(config.Cors, ", ")
	if sites != "" {
		app.Use(cors.New(cors.Config{
			AllowOrigins:     sites,
			AllowCredentials: true,
			AllowMethods:     "GET,POST,HEAD,PUT,DELETE,PATCH,OPTIONS",
			AllowHeaders:     "Origin,Content-Type,Accept,Content-Length,Accept-Language,Accept-Encoding,Connection,Access-Control-Allow-Origin,Authorization",
		}))
	}

	if config.Log.Web {
		app.Use(fiberzerolog.New(fiberzerolog.Config{
			Logger: log.Get(),
			// 기본값의 "url" 은 쿼리스트링을 포함해 GET /api/jwt?email=&password= 의
			// 비밀번호가 로그에 평문으로 남는다 — 쿼리스트링 없는 path 만 기록한다.
			Fields: []string{fiberzerolog.FieldIP, fiberzerolog.FieldLatency, fiberzerolog.FieldStatus, fiberzerolog.FieldMethod, fiberzerolog.FieldPath, fiberzerolog.FieldError},
		}))
	}

	app.Use(compress.New(compress.Config{
		Level: compress.LevelBestCompression,
	}))


	// 로그(webdata/log)·임시파일(webdata/temp)은 UploadPath 아래에 있으므로
	// 정적 공개 경로에서 제외한다.
	// 정적 핸들러와 같은 정규화 경로(fasthttp URI.Path)로 검사해 "//", "../" 우회를 막는다.
	// 또한 /webdata 아래는 업로드 이미지(허용 확장자)만 서빙한다 — .html/.svg/.js 등
	// 브라우저가 렌더링·실행할 수 있는 파일, 그리고 certs/ 같은 비공개 파일 노출을 막는다.
	app.Use(func(ctx *fiber.Ctx) error {
		p := string(ctx.Context().URI().Path())
		for _, blocked := range []string{"/webdata/log", "/webdata/temp", "/webdata/certs"} {
			if p == blocked || strings.HasPrefix(p, blocked+"/") {
				return ctx.SendStatus(fiber.StatusNotFound)
			}
		}
		if p == "/webdata" || strings.HasPrefix(p, "/webdata/") {
			if !global.IsImageExtension(path.Ext(p)) {
				return ctx.SendStatus(fiber.StatusNotFound)
			}
		}
		return ctx.Next()
	})

	// app.Static("/webdata", config.DocumentRoot)
	app.Static("/webdata", config.UploadPath, fiber.Static{
		// 업로드 파일은 이미지로만 해석되도록 MIME 스니핑을 끄고, 혹시 렌더링되더라도
		// 스크립트가 돌지 않게 sandbox CSP 를 건다.
		ModifyResponse: func(ctx *fiber.Ctx) error {
			ctx.Set("X-Content-Type-Options", "nosniff")
			ctx.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; sandbox")
			return nil
		},
	})

	router.SetRouter(app)

	app.Get("/*", func(ctx *fiber.Ctx) error {
		return ctx.SendFile(fmt.Sprintf("./%v/index.html", config.DocumentRoot), true)
	})

	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGHUP,
		syscall.SIGINT,
		syscall.SIGTERM,
		syscall.SIGQUIT)
	// Shutdown 은 리스너를 닫자마자 Listen 을 돌려보내므로, 그대로 두면 main 이 끝나 처리 중인 요청이 끊기고
	// 아래 정리도 실행되지 않는다. 신호로 끝날 때는 정리가 끝날 때까지 Http() 가 기다린다.
	signaled := make(chan struct{})
	done := make(chan struct{})
	go func() {
		<-c
		close(signaled)
		log.Info().Msg("Gracefully shutting down...")
		if err := app.ShutdownWithTimeout(shutdownTimeout); err != nil {
			log.Error().Str("error", err.Error()).Msg("Shutdown")
		}
		models.ClosePool()
		close(done)
	}()
	defer func() {
		select {
		case <-signaled:
			<-done
		default:
		}
	}()

	if config.Mode == "develop" || !config.Tls.Use {
		if err := app.Listen(":" + config.Port); err != nil {
			log.Error().Msg(err.Error())
		}
	} else {
		cer, err := tls.LoadX509KeyPair(config.Tls.Cert, config.Tls.Key)
		if err != nil {
			log.Error().Msg("TLS error")
			log.Error().Msg(err.Error())
			return
		}

		cert := &tls.Config{Certificates: []tls.Certificate{cer}}

		ln, err := tls.Listen("tcp", ":"+config.Port, cert)
		if err != nil {
			log.Error().Msg(err.Error())
			return
		}

		if err := app.Listener(ln); err != nil {
			log.Error().Msg(err.Error())
		}
	}
}
