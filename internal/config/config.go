// Package config loads ReqBox runtime configuration from environment
// variables, with command-line flags able to override them.
package config

import (
	"flag"
	"os"
	"strconv"
)

// Config holds runtime settings.
type Config struct {
	Host         string
	Port         int
	DBPath       string
	PIN          string
	DNS          string // optional "host:port" DNS server override for outbound requests
	HistoryLimit int
}

// Addr returns the listen address.
func (c Config) Addr() string {
	return c.Host + ":" + strconv.Itoa(c.Port)
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// Load reads configuration from env vars and the given command-line args.
func Load(args []string) (Config, bool, error) {
	c := Config{
		Host:         env("REQBOX_HOST", "0.0.0.0"),
		Port:         envInt("REQBOX_PORT", 3000),
		DBPath:       env("REQBOX_DB", "./data/reqbox.db"),
		PIN:          os.Getenv("REQBOX_PIN"),
		DNS:          os.Getenv("REQBOX_DNS"),
		HistoryLimit: envInt("REQBOX_HISTORY_LIMIT", 200),
	}
	fs := flag.NewFlagSet("reqbox", flag.ContinueOnError)
	fs.StringVar(&c.Host, "host", c.Host, "listen host (env REQBOX_HOST)")
	fs.IntVar(&c.Port, "port", c.Port, "listen port (env REQBOX_PORT)")
	fs.StringVar(&c.DBPath, "db", c.DBPath, "SQLite database path (env REQBOX_DB)")
	fs.StringVar(&c.DNS, "dns", c.DNS, "DNS server host:port for outbound requests (env REQBOX_DNS)")
	showVersion := fs.Bool("version", false, "print version and exit")
	if err := fs.Parse(args); err != nil {
		return c, false, err
	}
	if c.HistoryLimit <= 0 {
		c.HistoryLimit = 200
	}
	return c, *showVersion, nil
}
