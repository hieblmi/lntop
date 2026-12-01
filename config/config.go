package config

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

type Config struct {
	RoutingLog RoutingLog `toml:"routing_log"`
	Logger     Logger     `toml:"logger"`
	Network    Network    `toml:"network"`
	Loop       *Loop      `toml:"loop"`
	Views      Views      `toml:"views"`
}

// Loop holds the configuration for an optional loopd backend. When nil or when
// Enabled is false, lntop runs without Loop integration.
type Loop struct {
	Enabled         bool   `toml:"enabled"`
	Address         string `toml:"address"`
	Cert            string `toml:"cert"`
	Macaroon        string `toml:"macaroon"`
	MacaroonTimeOut int64  `toml:"macaroon_timeout"`
	MaxMsgRecvSize  int    `toml:"max_msg_recv_size"`
}

type RoutingLog struct {
	Path      string `toml:"path"`
	MaxSizeMB int    `toml:"max_size_mb"`
}

type Logger struct {
	Type string `toml:"type"`
	Dest string `toml:"dest"`
}

type Network struct {
	Name            string  `toml:"name"`
	Type            string  `toml:"type"`
	Address         string  `toml:"address"`
	Cert            string  `toml:"cert"`
	Macaroon        string  `toml:"macaroon"`
	MacaroonTimeOut int64   `toml:"macaroon_timeout"`
	MacaroonIP      string  `toml:"macaroon_ip"`
	MaxMsgRecvSize  int     `toml:"max_msg_recv_size"`
	ConnTimeout     int64   `toml:"conn_timeout"`
	PoolCapacity    int     `toml:"pool_capacity"`
	Aliases         Aliases `toml:"aliases"`
}

type Views struct {
	Channels     *View `toml:"channels"`
	Transactions *View `toml:"transactions"`
	Routing      *View `toml:"routing"`
	FwdingHist   *View `toml:"fwdinghist"`
	Received     *View `toml:"received"`
	Payments     *View `toml:"payments"`
	Loop         *View `toml:"loop"`
	LoopDeposits *View `toml:"loop_deposits"`
}

type ColumnOptions map[string]map[string]string

type View struct {
	Columns []string      `toml:"columns"`
	Options ColumnOptions `toml:"options"`
}

func (co ColumnOptions) GetOption(columnName, option string) string {
	o, ok := co[columnName]
	if !ok {
		return ""
	}
	return o[option]
}

type Aliases map[string]string

func Load(path string) (*Config, error) {
	c := &Config{}

	if path == "" {
		usr, err := user.Current()
		if err != nil {
			return nil, err
		}
		path, err = defaultConfigFile(filepath.Join(usr.HomeDir, ".lntop"))
		if err != nil {
			return nil, err
		}
	}

	err := loadFromPath(path, c)
	if err != nil {
		return nil, err
	}

	return c, nil
}

// loadFromPath loads the configuration from configuration file path.
func loadFromPath(path string, out interface{}) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return toml.Unmarshal(data, out)
}

// defaultConfigFile publishes a complete initial config without replacing an
// existing file, even when two instances start together.
func defaultConfigFile(dir string) (string, error) {
	name := filepath.Join(dir, "config.toml")
	if _, err := os.Stat(name); err == nil || !errors.Is(err, os.ErrNotExist) {
		return name, err
	}
	if _, explicit := os.LookupEnv("MACAROON_PATH"); !explicit && os.Getenv("LNCLI_MACAROONPATH") == "" {
		switch network := defaultNetwork(); network {
		case "mainnet", "testnet", "testnet4", "regtest", "simnet", "signet":
		default:
			return "", fmt.Errorf("unknown LNCLI_NETWORK %q", network)
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".config-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.WriteString(DefaultFileContent())
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return "", err
	}
	if err := os.Link(tmp.Name(), name); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	return name, nil
}
