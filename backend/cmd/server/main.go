// Command server is the process shell: read configuration, build the
// infrastructure adapters, hand them to the composition root, serve, drain.
// It holds no business rule and no container of dependencies.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"bashart/backend/assembly"
	"bashart/backend/cmd/server/infra"
	"bashart/backend/foundation/clock"
	"bashart/backend/foundation/credential"
	"bashart/backend/foundation/id"
	"bashart/backend/foundation/outbound"
	"bashart/backend/migrations"
)

// Build metadata is stamped at link time through -X ldflags; the BASHART_* env
// vars are the bootstrap fallback. Empty strings surface as "unknown" in the
// administrator runtime surface rather than a fabricated version.
var (
	buildVersion   = ""
	buildRevision  = ""
	buildBuildTime = ""
)

func main() {
	log.SetFlags(log.LstdFlags | log.LUTC)
	if err := run(); err != nil {
		log.Printf("server: fatal: %v", err)
		os.Exit(1)
	}
	log.Print("server: drained")
}

func run() error {
	cfg, err := infra.LoadConfig(os.Getenv)
	if err != nil {
		return err
	}
	// Persisted credentials (the admin mail_config SMTP password) are sealed
	// with this key. Serving without it would either write cleartext or make
	// every saved credential unreadable, so a missing key stops startup before
	// the database or listener is touched.
	if len(cfg.CredentialKey) != credential.KeySize {
		return fmt.Errorf("%w: BASHART_CREDENTIAL_KEY is required (64 hex characters)", infra.ErrInvalidConfig)
	}
	if err := requireStableKeys(os.Getenv); err != nil {
		return err
	}
	// The configured timezone is the business-day boundary used by maintenance
	// reconciliation. LoadConfig already validated the name; Zone resolves it
	// without a silent fallback.
	location, err := clock.Zone(cfg.Timezone, infra.DefaultTimezone)
	if err != nil {
		return fmt.Errorf("timezone wiring: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// The process start instant is the uptime origin of the performance surface.
	startedAt := time.Now()

	db, err := infra.OpenDatabase(cfg.Database)
	if err != nil {
		return err
	}
	defer func() {
		if err := infra.CloseDatabase(db); err != nil {
			log.Printf("server: close database: %v", err)
		}
	}()

	// The schema must exist before any store is built or any request is served.
	// The dialect is the one configuration selected, not a hard-coded default.
	if err := applyMigrations(ctx, db, cfg.Database.Driver); err != nil {
		return err
	}

	// The Redis driver is selected by configuration: "redis" (default) wires the
	// go-redis client, "memory" wires the in-process commander. Both expose Close,
	// so one defer covers shutdown in either mode.
	log.Printf("server: redis driver=%s", cfg.Redis.Driver)
	var cmd infra.Commander
	var closeRedis func() error
	// Redis INFO / DBSIZE / pool counters are the read-only diagnostic axes of
	// the administrator performance surface. Only the go-redis driver can answer
	// them; the in-process memory commander has no server and no client pool, so
	// those axes stay unwired.
	var redisInfo func(context.Context) (string, error)
	var redisDBSize func(context.Context) (int64, error)
	var redisPool func() assembly.RedisPoolStats
	switch cfg.Redis.Driver {
	case "memory":
		memoryCmd := infra.NewMemoryCommander()
		cmd = memoryCmd
		closeRedis = memoryCmd.Close
	default: // "redis" — LoadConfig already whitelisted the driver.
		redisClient, err := infra.NewRedisClientFromConfig(cfg.Redis)
		if err != nil {
			return fmt.Errorf("redis wiring: %w", err)
		}
		cmd = redisClient
		closeRedis = redisClient.Close
		redisInfo = redisClient.Info
		redisDBSize = redisClient.DBSize
		// The pool counters are local accounting of the client this process
		// opened. The infra snapshot and the capability wire type carry the same
		// six int64 counters, so the composition root converts once here instead
		// of keeping a second field-by-field mapping.
		redisPool = func() assembly.RedisPoolStats {
			return assembly.RedisPoolStats(redisClient.PoolStats())
		}
	}
	defer func() {
		if err := closeRedis(); err != nil {
			log.Printf("server: close redis: %v", err)
		}
	}()
	redis, err := infra.NewRedis(cfg.Redis, cmd)
	if err != nil {
		return err
	}

	// Storage pairs the final-object backend (local volume by default, or an
	// S3-compatible endpoint when BASHART_STORAGE_DRIVER=s3) with the local
	// staging volume used by the offload fallback and probing. This env block
	// is the first-bootstrap default: a persisted storage.system row overrides
	// the active backend through the builders below.
	localRoot := valueOr(os.Getenv("BASHART_STORAGE_LOCAL_ROOT"), "./data/objects")
	freeBudget := intEnv("BASHART_STORAGE_FREE_BUDGET_BYTES")
	storage, err := infra.NewStorage(cfg.Storage, localRoot, freeBudget)
	if err != nil {
		return err
	}

	outboundClient, err := outbound.New(outbound.Deps{})
	if err != nil {
		return err
	}
	allowInsecureChannels := valueOr(os.Getenv("BASHART_ALLOW_INSECURE_CHANNEL_BASE_URL"), "false") == "true"
	providerOutbound, err := assembly.NewProviderOutbound(allowInsecureChannels)
	if err != nil {
		return err
	}

	providers, providerWarning, err := assembly.OAuthProviders(os.Getenv("BASHART_OAUTH_PROVIDERS_JSON"))
	if err != nil {
		return err
	}
	if providerWarning != "" {
		log.Printf("server: WARNING %s", providerWarning)
	}

	// Runtime delivery is driven by the persisted mail_config row: the mail
	// capability reads it and calls this factory on every attempt, so an admin
	// save takes effect without a restart and a disabled/absent row fails closed.
	// The optional BASHART_SMTP_* block is only a bootstrap default for the first
	// startup, when no row exists yet.
	mailDeps := assembly.MailDeps{
		SenderFactory: infra.NewSMTPSender,
		ConfigKey:     cfg.CredentialKey,
	}
	if cfg.SMTP != (infra.SMTPConfig{}) {
		mailDeps.Bootstrap = &assembly.MailBootstrapConfig{
			Host:     cfg.SMTP.Host,
			Port:     cfg.SMTP.Port,
			Username: cfg.SMTP.Username,
			Password: cfg.SMTP.Password,
			From:     cfg.SMTP.From,
		}
	}
	platformDeps := assembly.PlatformDeps{
		Workbench: assembly.WorkbenchDeps{
			Slice1: assembly.Slice1Deps{
				DB:            db,
				SQLDialect:    cfg.Database.Driver,
				KV:            kvAdapter{redis: redis},
				Now:           time.Now,
				NewID:         randomID,
				CredentialKey: cfg.CredentialKey,
				Assets: assembly.AssetsDeps{
					Objects: storage.Objects,
					Local:   storage.Local,
					SealKey: descriptorKey(),
					// ActiveStorageBuilder maps the persisted platform runtime onto
					// the infra drivers; assembly owns the persisted-vs-env decision.
					ActiveStorageBuilder: func(snap assembly.PlatformStorageRuntime, tuning assembly.StorageTuning) (assembly.Objects, assembly.Local, error) {
						built, err := infra.NewStorage(platformSnapshotToStorageConfig(snap, tuning), localRoot, freeBudget)
						if err != nil {
							return nil, nil, err
						}
						return built.Objects, built.Local, nil
					},
					// LocationDriverBuilder maps one decoded placement snapshot onto
					// its driver. The resolver opens the sealed credential copy first.
					LocationDriverBuilder: func(cfg assembly.PlacementDriverConfig, tuning assembly.StorageTuning) (assembly.Objects, error) {
						built, err := infra.NewStorage(placementToStorageConfig(cfg, tuning), localRoot, freeBudget)
						if err != nil {
							return nil, err
						}
						return built.Objects, nil
					},
				},
				Identity: assembly.IdentityDeps{
					Providers:         providers,
					Scopes:            splitList(valueOr(os.Getenv("BASHART_AUTHZ_SCOPES"), "user,asset,audit,settings,workbench,project,drama,agent,canvas")),
					GrantKeys:         grantKeys("BASHART_GRANT_KEYS"),
					AcceptedGrantKeys: grantKeys("BASHART_ACCEPTED_GRANT_KEYS"),
					Outbound:          outboundClient,
				},
				Mail: mailDeps,
				Billing: assembly.BillingDeps{
					Provider: cfg.BillingProvider,
					// Billing clocks come from BASHART_BILLING_*; the resolver still
					// overlays the live auto_refund_enabled policysettings switch.
					Thresholds: assembly.BillingThresholdsFromDurations(cfg.BillingReviewStaleAfter, cfg.BillingAutoRefundCutoff),
					Location:   location,
				},
				// The administrator performance surface reads the process itself:
				// the database pool through the shared handle, plus Redis INFO and
				// the client pool counters when the RESP driver is active (the
				// memory driver has neither, so those axes stay unwired instead of
				// reporting fabricated zeros).
				Observability: assembly.ObservabilityDeps{
					RedisInfo:   redisInfo,
					RedisDBSize: redisDBSize,
					RedisPool:   redisPool,
					Version:     strings.TrimSpace(valueOr(os.Getenv("BASHART_VERSION"), buildVersion)),
					Revision:    strings.TrimSpace(valueOr(os.Getenv("BASHART_REVISION"), buildRevision)),
					BuildTime:   strings.TrimSpace(valueOr(os.Getenv("BASHART_BUILD_TIME"), buildBuildTime)),
					StartedAt:   startedAt,
				},
			},
			ProviderOutbound:            providerOutbound,
			AllowInsecureChannelBaseURL: allowInsecureChannels,
		},
		DramaFFmpeg: strings.TrimSpace(valueOr(os.Getenv("BASHART_DRAMA_FFMPEG"), "ffmpeg")),
	}
	graph, err := assembly.BuildPlatform(platformDeps)
	if err != nil {
		return err
	}
	// The persisted storage.system row, when present, is the active backend
	// authority; the env block is bootstrap-only. This check only surfaces a
	// failed persisted-row read.
	if err := checkStorageConsistency(ctx, graph); err != nil {
		return err
	}
	// The Node-owned Agent worker is the only Agent writer. Go mounts the
	// authenticated public gateway, owner check and the Task/Billing/model/
	// tool/context platform ports; it has no Agent scheduler or legacy loop.
	workerCfg, err := assembly.AgentWorkerWiringConfigFromEnv(os.Getenv)
	if err != nil {
		return fmt.Errorf("agent worker wiring config: %w", err)
	}
	if _, err := assembly.AttachAgentWorker(graph, platformDeps, workerCfg); err != nil {
		return fmt.Errorf("agent worker wiring: %w", err)
	}

	// Maintenance and workers start with the graph and stop before the DB/Redis
	// defers run. The worker group is held as a handle so shutdown can bound
	// its drain after HTTP and maintenance: HTTP drain → maintenance → workers
	// → deferred DB/Redis closes.
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()
	stopMaintenance, err := startMaintenance(runCtx, graph.Slice1, assembly.MaintenanceDeps{
		KV:       kvAdapter{redis: redis},
		Now:      time.Now,
		Location: location,
		NewID:    randomID,
	})
	if err != nil {
		return fmt.Errorf("maintenance wiring: %w", err)
	}
	workers := graph.StartWorkers(runCtx, time.Second)

	server := &http.Server{
		Addr: cfg.HTTPAddr,
		// The request-meta middleware is the single HTTP entry point that binds
		// request/trace ids into the request context; surfaces read them through
		// foundation/requestmeta, not by parsing headers again.
		Handler:      assembly.RequestMetaHandler(graph.Routes, randomID),
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  cfg.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("server: listening on %s (tz=%s, db=%s, drivers=%v)", cfg.HTTPAddr, cfg.Timezone, cfg.Database.Driver, infra.RegisteredDrivers())
		errCh <- server.ListenAndServe()
	}()

	var listenErr error
	select {
	case <-ctx.Done():
		log.Print("server: shutdown signal received")
	case serveErr := <-errCh:
		if !errors.Is(serveErr, http.ErrServerClosed) {
			listenErr = fmt.Errorf("listen: %w", serveErr)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	// Shutdown order: HTTP drain → maintenance stop → bounded worker wait →
	// deferred DB/Redis closes (on return). Maintenance and workers each get
	// their own bounded wait so a stuck loop cannot hold the process open.
	maintenanceCtx, cancelMaintenance := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancelMaintenance()
	var shutdownErr error
	if listenErr == nil {
		// HTTP drains first; the run context was already cancelled with the
		// signal, so maintenance and workers wind down while Shutdown waits.
		if err := server.Shutdown(shutdownCtx); err != nil {
			shutdownErr = fmt.Errorf("shutdown: %w", err)
		}
	}
	// Cancel the shared run context explicitly: on the listen-error path no
	// signal arrived, yet maintenance and workers must still stop before the
	// deferred DB/Redis closes run.
	cancelRun()
	if err := stopMaintenance(maintenanceCtx); err != nil {
		log.Printf("server: WARNING maintenance did not stop before the shutdown timeout: %v", err)
	}
	workerCtx, cancelWorkers := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancelWorkers()
	if err := workers.Wait(workerCtx); err != nil {
		log.Printf("server: WARNING workers did not stop before the shutdown timeout: %v", err)
	}
	if shutdownErr != nil {
		return shutdownErr
	}
	return listenErr
}

// requireStableKeys refuses to start with the old per-process random fallbacks.
// Worker-grant HMAC keys and the resource-descriptor key are shared state:
// different instances (or a restart) must agree on them, so production always
// supplies valid material. AcceptedGrantKeys is optional (it only validates a
// retired key while rotating), but when present every entry must be valid.
func requireStableKeys(lookup func(string) string) error {
	if err := validateGrantKeyEnv(strings.TrimSpace(lookup("BASHART_GRANT_KEYS")), true); err != nil {
		return fmt.Errorf("%w: BASHART_GRANT_KEYS %v", infra.ErrInvalidConfig, err)
	}
	if err := validateGrantKeyEnv(strings.TrimSpace(lookup("BASHART_ACCEPTED_GRANT_KEYS")), false); err != nil {
		return fmt.Errorf("%w: BASHART_ACCEPTED_GRANT_KEYS %v", infra.ErrInvalidConfig, err)
	}
	rawDescriptor := strings.TrimSpace(lookup("BASHART_DESCRIPTOR_KEY"))
	if rawDescriptor == "" {
		return fmt.Errorf("%w: BASHART_DESCRIPTOR_KEY is required (64 hex characters)", infra.ErrInvalidConfig)
	}
	key, err := hex.DecodeString(rawDescriptor)
	if err != nil || len(key) != 32 {
		return fmt.Errorf("%w: BASHART_DESCRIPTOR_KEY must be 64 hex characters", infra.ErrInvalidConfig)
	}
	return nil
}

// checkStorageConsistency verifies the persisted storage.system row is readable.
// The persisted row is the runtime authority: BASHART_STORAGE_* is only the
// first-bootstrap default, so a persisted row no longer has to agree with env.
// An absent row leaves the env bootstrap backend in place; a read failure fails
// closed. There is no hot reload: a persisted change takes effect on restart.
func checkStorageConsistency(ctx context.Context, graph *assembly.Platform) error {
	_, _, _, _, err := graph.Slice1.SystemStorageSetting(ctx)
	if err != nil {
		return fmt.Errorf("storage consistency: read storage.system: %w", err)
	}
	return nil
}

// platformSnapshotToStorageConfig maps the persisted platform runtime onto the
// infra StorageConfig shape. It only projects fields; driver rules and
// validation stay in infra.NewStorage.
func platformSnapshotToStorageConfig(snap assembly.PlatformStorageRuntime, tuning assembly.StorageTuning) infra.StorageConfig {
	delivery := infra.Delivery{
		Provider:          snap.Driver,
		CDNBaseURL:        snap.CDNBaseURL,
		CDNAuthMode:       snap.CDNAuthMode,
		RequireCDN:        snap.RequireCDN,
		AllowPrivateProxy: snap.AllowPrivateProxy,
		PathPrefix:        snap.PathPrefix,
	}
	tuningOut := infra.StorageTuning{
		TransferTimeout:        tuning.TransferTimeout,
		MaxErrorBodyBytes:      tuning.MaxErrorBodyBytes,
		MaxBufferedUploadBytes: tuning.MaxBufferedUploadBytes,
	}
	switch snap.Driver {
	case "local":
		return infra.StorageConfig{Driver: "local", Local: infra.LocalConfig{PublicBaseURL: snap.PublicBaseURL}, Delivery: delivery, Tuning: tuningOut}
	case "s3":
		return infra.StorageConfig{Driver: "s3", S3: infra.S3Config{
			Endpoint:          snap.Endpoint,
			Region:            snap.Region,
			Bucket:            snap.Bucket,
			AccessKeyID:       snap.AccessKeyID,
			SecretAccessKey:   snap.AccessKeySecretPlain,
			SessionToken:      snap.SessionTokenPlain,
			Preset:            snap.S3Preset,
			PathStyle:         snap.PathStyle,
			PathStyleExplicit: snap.PathStyle,
			CDNBaseURL:        snap.CDNBaseURL,
			Secure:            !strings.HasPrefix(snap.Endpoint, "http://"),
		}, Delivery: delivery, Tuning: tuningOut}
	case "aliyun":
		return infra.StorageConfig{Driver: "aliyun", Aliyun: infra.AliyunConfig{
			Endpoint:        snap.Endpoint,
			Bucket:          snap.Bucket,
			AccessKeyID:     snap.AccessKeyID,
			SecretAccessKey: snap.AccessKeySecretPlain,
			CDNBaseURL:      snap.CDNBaseURL,
		}, Delivery: delivery, Tuning: tuningOut}
	case "tencent":
		return infra.StorageConfig{Driver: "tencent", Tencent: infra.TencentConfig{
			Endpoint:        snap.Endpoint,
			Region:          snap.Region,
			Bucket:          snap.Bucket,
			AccessKeyID:     snap.AccessKeyID,
			SecretAccessKey: snap.AccessKeySecretPlain,
			CDNBaseURL:      snap.CDNBaseURL,
		}, Delivery: delivery, Tuning: tuningOut}
	case "volcengine":
		return infra.StorageConfig{Driver: "volcengine", Volcengine: infra.VolcengineConfig{
			Endpoint:        snap.Endpoint,
			Region:          snap.Region,
			Bucket:          snap.Bucket,
			AccessKeyID:     snap.AccessKeyID,
			SecretAccessKey: snap.AccessKeySecretPlain,
			CDNBaseURL:      snap.CDNBaseURL,
		}, Delivery: delivery, Tuning: tuningOut}
	case "qiniu":
		return infra.StorageConfig{Driver: "qiniu", Qiniu: infra.QiniuConfig{
			Endpoint:        snap.Endpoint,
			Region:          snap.Region,
			Bucket:          snap.Bucket,
			AccessKeyID:     snap.AccessKeyID,
			SecretAccessKey: snap.AccessKeySecretPlain,
			CDNBaseURL:      snap.CDNBaseURL,
		}, Delivery: delivery, Tuning: tuningOut}
	default:
		return infra.StorageConfig{Driver: snap.Driver, Delivery: delivery, Tuning: tuningOut}
	}
}

// placementToStorageConfig maps one decoded placement snapshot onto the infra
// StorageConfig shape. Fields the snapshot does not carry (region for some
// drivers, s3 preset, path style, CDN auth mode) stay at infra defaults.
func placementToStorageConfig(cfg assembly.PlacementDriverConfig, tuning assembly.StorageTuning) infra.StorageConfig {
	rt := assembly.PlatformStorageRuntime{
		PlatformStorageConfig: assembly.PlatformStorageConfig{
			Driver:            cfg.Provider,
			Bucket:            cfg.Bucket,
			Endpoint:          cfg.Endpoint,
			Region:            cfg.Region,
			PathPrefix:        cfg.PathPrefix,
			PublicBaseURL:     cfg.PublicBaseURL,
			CDNBaseURL:        cfg.CDNBaseURL,
			CDNAuthMode:       cfg.CDNAuthMode,
			RequireCDN:        cfg.RequireCDN,
			AllowPrivateProxy: cfg.AllowPrivateProxy,
			AccessKeyID:       cfg.AccessKeyID,
			S3Preset:          cfg.S3Preset,
			PathStyle:         cfg.PathStyle,
		},
		AccessKeySecretPlain: cfg.AccessKeySecret,
		SessionTokenPlain:    cfg.SessionToken,
	}
	return platformSnapshotToStorageConfig(rt, tuning)
}

func validateGrantKeyEnv(raw string, required bool) error {
	if raw == "" {
		if required {
			return fmt.Errorf("is required (comma-separated hex keys of at least 32 bytes)")
		}
		return nil
	}
	keys := 0
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, err := hex.DecodeString(part)
		if err != nil || len(key) < 32 {
			return fmt.Errorf("entry must be hex of at least 32 bytes")
		}
		keys++
	}
	if keys == 0 {
		return fmt.Errorf("must contain at least one key")
	}
	return nil
}

// startMaintenance constructs the runtime and starts its job goroutines on a
// context derived from ctx. The returned function cancels the runtime and waits
// for Run to return (all job goroutines stopped), bounded by waitCtx.
func startMaintenance(ctx context.Context, graph *assembly.Slice1, deps assembly.MaintenanceDeps) (func(context.Context) error, error) {
	runtime, err := assembly.NewMaintenance(graph, deps)
	if err != nil {
		return nil, err
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.Run(runCtx)
	}()
	return func(waitCtx context.Context) error {
		cancel()
		select {
		case <-done:
			return nil
		case <-waitCtx.Done():
			return waitCtx.Err()
		}
	}, nil
}

// randomID mints the UUIDv7 that names the maintenance runtime instance.
func randomID() (string, error) {
	generator, err := id.New(id.Deps{Now: time.Now, Rand: rand.Reader})
	if err != nil {
		return "", err
	}
	return generator.UUIDv7()
}

// agentWorkerAuthenticator verifies the internal worker bearer token without
// logging it. The token is deployment configuration and never has a default;
// when absent every authentication attempt fails closed.
func agentWorkerAuthenticator(lookup func(string) string) func(context.Context, string) (string, error) {
	token := strings.TrimSpace(lookup("BASHART_AGENT_WORKER_TOKEN"))
	workerID := strings.TrimSpace(lookup("BASHART_AGENT_WORKER_ID"))
	if workerID == "" {
		workerID = "pi-worker-1"
	}
	return func(_ context.Context, presented string) (string, error) {
		if token == "" || presented == "" ||
			subtle.ConstantTimeCompare([]byte(strings.TrimSpace(presented)), []byte(token)) != 1 {
			return "", fmt.Errorf("%w: worker authentication failed", errors.New("unauthorized"))
		}
		return workerID, nil
	}
}

// applyMigrations is the boot-time schema step: every pending embedded
// migration is applied (or confirmed applied) before the graph is built. It is
// a named helper so the startup test exercises the same call main makes, with
// the dialect taken straight from cfg.Database.Driver.
func applyMigrations(ctx context.Context, db *sql.DB, dialect string) error {
	return migrations.ApplyDialect(ctx, db, dialect)
}

// kvAdapter is the rename layer between the process Redis adapter and the
// semantic KV seam the composition root consumes.
type kvAdapter struct {
	redis *infra.Redis
}

func (a kvAdapter) Incr(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	if delta == 1 {
		return a.redis.Counter(ctx, key, ttl)
	}
	return a.redis.CounterBy(ctx, key, delta, ttl)
}

func (a kvAdapter) Remember(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return a.redis.Remember(ctx, key, ttl)
}

func (a kvAdapter) Lease(ctx context.Context, key string, ttl time.Duration) (func() error, bool, error) {
	return a.redis.TryAcquire(ctx, key, ttl)
}

func (a kvAdapter) Get(ctx context.Context, key string) (string, bool, error) {
	return a.redis.Get(ctx, key)
}

func (a kvAdapter) Put(ctx context.Context, key, value string, ttl time.Duration) error {
	return a.redis.Put(ctx, key, value, ttl)
}

func (a kvAdapter) Delete(ctx context.Context, keys ...string) error {
	return a.redis.Delete(ctx, keys...)
}

func (a kvAdapter) Publish(ctx context.Context, channel, payload string) error {
	return a.redis.Publish(ctx, channel, payload)
}

// grantKeys decodes a comma-separated hex list of worker-grant HMAC keys.
func grantKeys(env string) [][]byte {
	raw := strings.TrimSpace(os.Getenv(env))
	if raw == "" {
		if env == "BASHART_GRANT_KEYS" {
			key := make([]byte, 32)
			if derr := fillRandom(key); derr != nil {
				log.Printf("server: WARNING cannot mint a grant key: %v", derr)
				return nil
			}
			log.Print("server: WARNING BASHART_GRANT_KEYS is unset; using an ephemeral worker-grant key (single-instance only)")
			return [][]byte{key}
		}
		return nil
	}
	var keys [][]byte
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key, err := hex.DecodeString(part)
		if err != nil || len(key) < 32 {
			log.Printf("server: WARNING %s entry is not hex of at least 32 bytes", env)
			continue
		}
		keys = append(keys, key)
	}
	return keys
}

// descriptorKey reads the AES-256 descriptor key (hex, 32 bytes).
func descriptorKey() []byte {
	raw := strings.TrimSpace(os.Getenv("BASHART_DESCRIPTOR_KEY"))
	if raw == "" {
		log.Print("server: WARNING BASHART_DESCRIPTOR_KEY is unset; resource URLs use an ephemeral key")
		key := make([]byte, 32)
		if err := fillRandom(key); err != nil {
			log.Printf("server: WARNING cannot mint a descriptor key: %v", err)
			return nil
		}
		return key
	}
	key, err := hex.DecodeString(raw)
	if err != nil || len(key) != 32 {
		log.Print("server: WARNING BASHART_DESCRIPTOR_KEY must be 64 hex characters; resource URLs stay unconfigured")
		return nil
	}
	return key
}

func fillRandom(buf []byte) error {
	_, err := rand.Read(buf)
	return err
}

func intEnv(name string) int64 {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return 0
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		log.Printf("server: WARNING %s is not a non-negative integer", name)
		return 0
	}
	return n
}

func splitList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func valueOr(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
