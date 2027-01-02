package config

import (
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

type RedisCfg struct {
	Addr             string   `yaml:"addr"`
	Password         string   `yaml:"password"`
	DB               int      `yaml:"db"`
	PoolSize         int      `yaml:"pool_size"`
	MinIdleConns     int      `yaml:"min_idle_conns"`
	MasterName       string   `yaml:"master_name"`
	SentinelAddrs    []string `yaml:"sentinel_addrs"`
	SentinelPassword string   `yaml:"sentinel_password"`
}

func (c RedisCfg) Validate() error {
	if c.DB < 0 {
		return fmt.Errorf("redis.db must be nonnegative")
	}
	if c.PoolSize < 0 || c.MinIdleConns < 0 || (c.PoolSize > 0 && c.MinIdleConns > c.PoolSize) {
		return fmt.Errorf("redis.pool_size and redis.min_idle_conns must be nonnegative and idle must not exceed an explicit pool size")
	}
	if c.MasterName == "" && len(c.SentinelAddrs) == 0 {
		if c.SentinelPassword != "" {
			return fmt.Errorf("redis.sentinel_password requires Sentinel")
		}
		return nil
	}
	if name := strings.TrimSpace(c.MasterName); name == "" || name != c.MasterName || len(c.SentinelAddrs) == 0 {
		return fmt.Errorf("redis.master_name and redis.sentinel_addrs must be set together without surrounding spaces")
	}
	if c.Addr != "" {
		return fmt.Errorf("redis.addr cannot be combined with Sentinel")
	}
	for i, addr := range c.SentinelAddrs {
		if !validSentinelAddr(addr) {
			return fmt.Errorf("redis.sentinel_addrs[%d] must be host:port with port 1..65535", i)
		}
	}
	return nil
}

var hostLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

func validSentinelAddr(addr string) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return false
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Is6() == strings.HasPrefix(addr, "[")
	}
	host = strings.TrimSuffix(host, ".")
	if strings.HasPrefix(addr, "[") || len(host) > 253 || strings.Trim(host, "0123456789.") == "" {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !hostLabel.MatchString(label) {
			return false
		}
	}
	return true
}

// WithDefaults resolves startup defaults after validation. A Sentinel client
// must discover the primary instead of inheriting a local Redis address.
func (c RedisCfg) WithDefaults() RedisCfg {
	if c.MasterName == "" && c.Addr == "" {
		c.Addr = "127.0.0.1:6379"
	}
	if c.PoolSize == 0 {
		c.PoolSize = max(64, 10*runtime.GOMAXPROCS(0))
	}
	if c.MinIdleConns == 0 {
		c.MinIdleConns = 8
	}
	c.MinIdleConns = min(c.MinIdleConns, c.PoolSize)
	return c
}
