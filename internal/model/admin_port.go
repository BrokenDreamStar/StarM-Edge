package model

import (
	"fmt"
	"strconv"

	"gorm.io/gorm"
)

const (
	// AdminListenPortKey 保存管理控制台的监听端口。端口只影响管理端自身，
	// 与网关的 HTTP/HTTPS 及端口转发相互独立。
	AdminListenPortKey = "admin.listen_port"

	DefaultAdminListenPort = 28080
	MinAdminListenPort     = 1
	MaxAdminListenPort     = 65535
)

// LoadAdminListenPort 读取已保存的管理端监听端口。返回 ok=false 表示尚未
// 保存过（或持久化值无效），调用方应回退到启动参数。
func LoadAdminListenPort(db *gorm.DB) (int, bool, error) {
	raw, present, err := getSettingWithPresence(db, AdminListenPortKey)
	if err != nil {
		return 0, false, err
	}
	if !present {
		return 0, false, nil
	}
	port, err := strconv.Atoi(raw)
	if err != nil || ValidateAdminListenPort(port) != nil {
		return 0, false, nil
	}
	return port, true, nil
}

// SaveAdminListenPort 持久化已经校验过的管理端监听端口。
func SaveAdminListenPort(db *gorm.DB, port int) error {
	if err := ValidateAdminListenPort(port); err != nil {
		return err
	}
	if err := SetSetting(db, AdminListenPortKey, strconv.Itoa(port)); err != nil {
		return fmt.Errorf("保存管理端端口失败：%w", err)
	}
	return nil
}

// ValidateAdminListenPort 校验用户输入的管理端监听端口。
func ValidateAdminListenPort(port int) error {
	if port < MinAdminListenPort || port > MaxAdminListenPort {
		return fmt.Errorf("项目端口必须在 %d 到 %d 之间", MinAdminListenPort, MaxAdminListenPort)
	}
	return nil
}
