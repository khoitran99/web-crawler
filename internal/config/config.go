package config

import (
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config is the root configuration for the whole application.
type Config struct {
	Crawler    CrawlerConfig
	Downloader DownloaderConfig
	Frontier   FrontierConfig
	Dedup      DedupConfig
	Storage    StorageConfig
	Redis      RedisConfig
	Postgres   PostgresConfig
	API        APIConfig
	Logging    LoggingConfig
}

type CrawlerConfig struct {
	Workers             int           `mapstructure:"workers"`
	MaxDepth            int           `mapstructure:"max_depth"`
	MaxURLLength        int           `mapstructure:"max_url_length"`
	SpiderTrapThreshold int           `mapstructure:"spider_trap_threshold"`
}

type DownloaderConfig struct {
	PageTimeout    time.Duration `mapstructure:"page_timeout"`
	MaxRedirects   int           `mapstructure:"max_redirects"`
	PolitenessDelay time.Duration `mapstructure:"politeness_delay"`
	UserAgent      string        `mapstructure:"user_agent"`
	DNSCacheTTL    time.Duration `mapstructure:"dns_cache_ttl"`
	RobotsCacheTTL time.Duration `mapstructure:"robots_cache_ttl"`
	MaxBodySize    int64         `mapstructure:"max_body_size"`
}

type FrontierConfig struct {
	NumPriorityQueues int           `mapstructure:"num_priority_queues"`
	NumBackQueues     int           `mapstructure:"num_back_queues"`
	BufferSize        int           `mapstructure:"buffer_size"`
	FlushInterval     time.Duration `mapstructure:"flush_interval"`
	LogPath           string        `mapstructure:"log_path"`
}

type DedupConfig struct {
	BloomCapacity       uint          `mapstructure:"bloom_capacity"`
	BloomFPRate         float64       `mapstructure:"bloom_fp_rate"`
	BloomPersistInterval time.Duration `mapstructure:"bloom_persist_interval"`
}

type StorageConfig struct {
	Backend      string `mapstructure:"backend"`
	HTMLPath     string `mapstructure:"html_path"`
	LRUCacheSize int    `mapstructure:"lru_cache_size"`
	S3Bucket     string `mapstructure:"s3_bucket"`
	S3Region     string `mapstructure:"s3_region"`
}

type RedisConfig struct {
	Addr     string `mapstructure:"addr"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
}

type PostgresConfig struct {
	DSN string `mapstructure:"dsn"`
}

type APIConfig struct {
	Addr                string        `mapstructure:"addr"`
	WSBroadcastInterval time.Duration `mapstructure:"ws_broadcast_interval"`
}

type LoggingConfig struct {
	Level  string `mapstructure:"level"`
	Format string `mapstructure:"format"`
}

// Load reads config from the given YAML file and overlays env vars.
// Env vars are uppercased with underscores: REDIS_ADDR, CRAWLER_WORKERS, etc.
func Load(configFile string) (*Config, error) {
	v := viper.New()

	// Defaults
	v.SetDefault("crawler.workers", 10)
	v.SetDefault("crawler.max_depth", 10)
	v.SetDefault("crawler.max_url_length", 2048)
	v.SetDefault("crawler.spider_trap_threshold", 10000)
	v.SetDefault("downloader.page_timeout", "10s")
	v.SetDefault("downloader.max_redirects", 5)
	v.SetDefault("downloader.politeness_delay", "1s")
	v.SetDefault("downloader.user_agent", "WebCrawler/1.0")
	v.SetDefault("downloader.dns_cache_ttl", "1h")
	v.SetDefault("downloader.robots_cache_ttl", "24h")
	v.SetDefault("downloader.max_body_size", 10_485_760)
	v.SetDefault("frontier.num_priority_queues", 5)
	v.SetDefault("frontier.num_back_queues", 100)
	v.SetDefault("frontier.buffer_size", 10000)
	v.SetDefault("frontier.flush_interval", "30s")
	v.SetDefault("frontier.log_path", "data/frontier.log")
	v.SetDefault("dedup.bloom_capacity", 1_000_000_000)
	v.SetDefault("dedup.bloom_fp_rate", 0.001)
	v.SetDefault("dedup.bloom_persist_interval", "5m")
	v.SetDefault("storage.backend", "local")
	v.SetDefault("storage.html_path", "data/html")
	v.SetDefault("storage.lru_cache_size", 10000)
	v.SetDefault("storage.s3_region", "us-east-1")
	v.SetDefault("redis.addr", "localhost:6379")
	v.SetDefault("redis.db", 0)
	v.SetDefault("postgres.dsn", "postgres://crawler:crawler@localhost:5432/webcrawler?sslmode=disable")
	v.SetDefault("api.addr", ":8080")
	v.SetDefault("api.ws_broadcast_interval", "1s")
	v.SetDefault("logging.level", "info")
	v.SetDefault("logging.format", "json")

	// File
	if configFile != "" {
		v.SetConfigFile(configFile)
		if err := v.ReadInConfig(); err != nil {
			return nil, err
		}
	}

	// Env vars (e.g. REDIS_ADDR, CRAWLER_WORKERS)
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	config := &Config{}
	if err := v.Unmarshal(config); err != nil {
		return nil, err
	}
	return config, nil
}
