package main

import (
	"fmt"
	"math/rand"
	"os"
	"runtime"
	"time"

	"fotstat/global/config"
	"fotstat/global/log"
	"fotstat/global/setting"
	"fotstat/models"
	"fotstat/services"
)

func main() {
	runtime.GOMAXPROCS(runtime.NumCPU())
	rand.New(rand.NewSource(time.Now().UnixNano()))

	log.Info().Str("Version", config.Version).Str("Mode", config.Mode).Msg("Start")

	// DB 설정(드라이버 이름·DSN 형식)이 틀리면 요청마다 실패하므로 시작할 때 멈춘다.
	if !models.NewConnection().IsConnect() {
		log.Error().Msg("Database: invalid configuration")
		os.Exit(1)
	}

	models.InitCache()

	tempPath := fmt.Sprintf("%v/temp", config.UploadPath)
	os.MkdirAll(tempPath, 777)
	os.Chmod(tempPath, os.FileMode(0755))

	setting.GetInstance()

	services.Http()
}