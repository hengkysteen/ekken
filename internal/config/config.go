package config

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	AppName    string
	Host       string
	Port       int
	DevUIPort  int
	Address    string
	DataDir    string
	AppVersion string
	PluginDir  string
	RepoURL    string
	Author     string
	Mode       string

	// cmd flag
	Verbose       bool
	DisableGinLog bool
}

// Do not edit this manually. Use Makefile for production builds.
var mode = "development"

// Source of Truth for Ekken versioning (Format: vYYYY.m.DD).
// After updating this version, use 'make tag' to create a new git tag.
var buildVersion = "v2026.12.16-alpha"

func LoadConfig() Config {
	dataDir := getEnv("EKKENDATA_DIR", defaultDataDir())
	host := getEnv("EKKENAPI_HOST", "localhost")
	port := getEnvInt("EKKENAPI_PORT", 11245)
	return Config{
		AppName:    "Ekken",
		Host:       host,
		Port:       port,
		DevUIPort:  getEnvInt("EKKEN_UI_PORT", 5173),
		Address:    net.JoinHostPort(host, strconv.Itoa(port)),
		DataDir:    dataDir,
		AppVersion: buildVersion,
		Mode:       mode,
		RepoURL:    "https://github.com/hengkysteen/ekken",
		Author:     "hengkysteen",
		PluginDir:  getEnv("EKKENPLUGIN_DIR", filepath.Join(dataDir, "plugins")),
	}
}

// LocalListenAddress returns an address that can only bind to a loopback interface.
func (c Config) LocalListenAddress() (string, error) {
	host := c.Host
	if strings.EqualFold(host, "localhost") {
		host = "127.0.0.1"
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.Unmap().IsLoopback() {
		return "", fmt.Errorf("EKKENAPI_HOST must be localhost or a loopback IP address")
	}
	if c.Port < 1 || c.Port > 65535 {
		return "", fmt.Errorf("EKKENAPI_PORT must be between 1 and 65535")
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(c.Port)), nil
}

func defaultDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", ".ekken")
	}
	return filepath.Join(home, ".ekken")
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}
