package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/BrokenDreamStar/StarM-Edge/internal/api"
	"github.com/BrokenDreamStar/StarM-Edge/internal/config"
	"github.com/BrokenDreamStar/StarM-Edge/internal/model"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/bus"
	cryptoutil "github.com/BrokenDreamStar/StarM-Edge/internal/pkg/crypto"
	"github.com/BrokenDreamStar/StarM-Edge/internal/pkg/logger"
	adminconsole "github.com/BrokenDreamStar/StarM-Edge/internal/service/admin"
	certmanager "github.com/BrokenDreamStar/StarM-Edge/internal/service/cert"
	"github.com/BrokenDreamStar/StarM-Edge/internal/service/ddns"
	"github.com/BrokenDreamStar/StarM-Edge/internal/service/gateway"
	"github.com/BrokenDreamStar/StarM-Edge/internal/service/tunnel"
	"github.com/BrokenDreamStar/StarM-Edge/internal/sysinfo"
)

func main() {
	if err := run(); err != nil {
		slog.Error("StarM-Edge exited", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Args[1:])
	if err != nil {
		return err
	}
	if err := cfg.EnsureDataDir(); err != nil {
		return err
	}
	masterKey, err := cfg.MasterKey()
	if err != nil {
		return err
	}
	encryptionKey, err := cryptoutil.DeriveKey(masterKey, "provider-credentials")
	if err != nil {
		return err
	}
	jwtSecret, err := cryptoutil.DeriveKey(masterKey, "admin-jwt")
	if err != nil {
		return err
	}

	log, logBuffer := logger.New(cfg.RingSize)
	slog.SetDefault(log)

	db, err := model.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	if cfg.ResetAdmin {
		if err := model.ResetAuth(db); err != nil {
			return fmt.Errorf("reset admin credentials: %w", err)
		}
		slog.Warn("admin credentials reset; complete the setup wizard in the browser")
	}
	authState, legacyDefault, err := model.EnsureAuthInitialized(db)
	if err != nil {
		return fmt.Errorf("initialize admin state: %w", err)
	}
	if !authState.Initialized {
		if legacyDefault {
			slog.Warn("legacy default admin password detected; setup required")
		}
		slog.Warn("admin console is not initialized; open the console to create the administrator account")
	}
	if cfg.AdminAllowPublic {
		slog.Warn("public admin access override is active", "flag", "--admin-allow-public")
	}
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("get database handle: %w", err)
	}
	defer sqlDB.Close()

	cipher, err := cryptoutil.NewCipher(encryptionKey)
	if err != nil {
		return err
	}

	events := bus.New()
	defer events.Close()

	certStore, err := certmanager.NewStore(cfg.CertDir())
	if err != nil {
		return fmt.Errorf("initialize certificate store: %w", err)
	}
	if err := certmanager.MigrateLegacy(db, certStore, log); err != nil {
		return fmt.Errorf("migrate certificates to files: %w", err)
	}

	certs, err := certmanager.NewManager(cfg, db, events, log, cipher, certStore)
	if err != nil {
		return fmt.Errorf("initialize certificate manager: %w", err)
	}
	certs.Start(context.Background())
	defer certs.Shutdown()

	gatewayManager := gateway.NewManager(cfg, db, events, log, certs)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := gatewayManager.Start(ctx); err != nil {
		return fmt.Errorf("start gateway: %w", err)
	}
	defer gatewayManager.Shutdown(context.Background())

	ddnsManager := ddns.NewManager(cfg, db, events, log, cipher)
	ddnsManager.Start(ctx)
	defer ddnsManager.Shutdown()

	tunnelManager := tunnel.NewManager(cfg, db, events, log, cipher)
	if err := tunnelManager.Start(ctx); err != nil {
		return fmt.Errorf("start tunnel manager: %w", err)
	}
	defer tunnelManager.Shutdown()

	sysInfo := sysinfo.Start(ctx, 2*time.Second, cfg.DataDir)
	apiServer := api.NewServer(cfg, db, events, log, logBuffer, cipher, certs, ddnsManager, tunnelManager, sysInfo, jwtSecret)

	adminServer, err := adminconsole.New(cfg, db, apiServer.Handler(), log)
	if err != nil {
		return err
	}
	apiServer.SetAdminController(adminServer)
	if err := adminServer.Start(); err != nil {
		return err
	}

	select {
	case <-ctx.Done():
		log.Info("shutting down")
	case err := <-adminServer.Errors():
		return fmt.Errorf("admin server: %w", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := adminServer.Shutdown(shutdownCtx); err != nil {
		log.Warn("admin shutdown", "error", err)
	}
	return nil
}
