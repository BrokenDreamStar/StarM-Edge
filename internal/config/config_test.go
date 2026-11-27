package config

import (
	"path/filepath"
	"testing"
)

func clearConfigEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"STARM_EDGE_DATA_DIR",
		"STARM_EDGE_DB_PATH",
		"STARM_EDGE_ADMIN_TLS_CERT",
		"STARM_EDGE_ADMIN_TLS_KEY",
	} {
		t.Setenv(key, "")
	}
}

func TestLoadDefaultsDataDirToHome(t *testing.T) {
	clearConfigEnv(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(nil) 失败：%v", err)
	}
	wantDir := filepath.Join(home, ".starm-edge")
	if cfg.DataDir != wantDir {
		t.Fatalf("DataDir = %q，期望 %q", cfg.DataDir, wantDir)
	}
	wantDB := filepath.Join(wantDir, "starm-edge.db")
	if cfg.DBPath != wantDB {
		t.Fatalf("DBPath = %q，期望 %q", cfg.DBPath, wantDB)
	}
}

func TestLoadDataDirPrecedence(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("HOME", t.TempDir())

	envDir := filepath.Join(t.TempDir(), "env-data")
	t.Setenv("STARM_EDGE_DATA_DIR", envDir)
	cfg, err := Load(nil)
	if err != nil {
		t.Fatalf("Load(nil) 失败：%v", err)
	}
	if cfg.DataDir != envDir {
		t.Fatalf("环境变量未被采用：DataDir = %q，期望 %q", cfg.DataDir, envDir)
	}

	flagDir := filepath.Join(t.TempDir(), "flag-data")
	cfg, err = Load([]string{"--data-dir", flagDir})
	if err != nil {
		t.Fatalf("Load(flag) 失败：%v", err)
	}
	if cfg.DataDir != flagDir {
		t.Fatalf("命令行参数未覆盖环境变量：DataDir = %q，期望 %q", cfg.DataDir, flagDir)
	}
}

func TestLoadDataDirWithoutHome(t *testing.T) {
	clearConfigEnv(t)
	t.Setenv("HOME", "")

	if _, err := Load(nil); err == nil {
		t.Fatal("HOME 缺失且未指定 --data-dir 时应返回错误")
	}

	explicit := filepath.Join(t.TempDir(), "explicit-data")
	cfg, err := Load([]string{"--data-dir", explicit})
	if err != nil {
		t.Fatalf("显式 --data-dir 时不应依赖 HOME：%v", err)
	}
	if cfg.DataDir != explicit {
		t.Fatalf("DataDir = %q，期望 %q", cfg.DataDir, explicit)
	}
}
