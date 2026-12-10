// Package config 从环境变量读取启动配置（docs/03 §11.1）。其余设置保存在数据库中。
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	HTTPPort      int
	DataDir       string
	RecordingsDir string
	LogLevel      slog.Level
}

func FromEnv() (Config, error) {
	return parse(os.Getenv)
}

func parse(getenv func(string) string) (Config, error) {
	c := Config{
		HTTPPort:      8800,
		DataDir:       "/data",
		RecordingsDir: "/recordings",
		LogLevel:      slog.LevelInfo,
	}
	if v := getenv("EASYEYE_HTTP_PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p < 1 || p > 65535 {
			return Config{}, fmt.Errorf("EASYEYE_HTTP_PORT: invalid port %q", v)
		}
		c.HTTPPort = p
	}
	if v := getenv("EASYEYE_DATA_DIR"); v != "" {
		c.DataDir = v
	}
	if v := getenv("EASYEYE_RECORDINGS_DIR"); v != "" {
		c.RecordingsDir = v
	}
	if v := getenv("EASYEYE_LOG_LEVEL"); v != "" {
		if err := c.LogLevel.UnmarshalText([]byte(strings.ToUpper(v))); err != nil {
			return Config{}, fmt.Errorf("EASYEYE_LOG_LEVEL: %w", err)
		}
	}
	return c, nil
}

func (c Config) HTTPAddr() string {
	return fmt.Sprintf(":%d", c.HTTPPort)
}
