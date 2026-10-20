package engine

import (
	"flag"
	"fmt"
	"github.com/BurntSushi/toml"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type Config struct {
	APIHost       string
	APIPort       int
	AdminHost     string
	AdminPort     int
	AdminPassword string
	DataDir       string
	Source        string
}

func exeDir() string {
	p, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(p)
}

type configFile struct {
	API struct {
		Host *string
		Port *uint16
	}
	Admin struct {
		Host         *string
		Port         *uint16
		Password     *string
		PasswordFile *string `toml:"password_file"`
	}
	Data struct{ Dir *string }
}

func parseConfig(text string) (configFile, error) {
	var f configFile
	m, err := toml.Decode(text, &f)
	if err == nil && len(m.Undecoded()) > 0 {
		err = fmt.Errorf("unknown setting: %s", m.Undecoded()[0])
	}
	return f, err
}
func LoadConfig(args []string, out io.Writer) (Config, error) {
	c := Config{APIHost: "127.0.0.1", APIPort: 8343, AdminHost: "127.0.0.1", AdminPort: 8342, DataDir: filepath.Join(exeDir(), "acalc-engine-data")}
	fs := flag.NewFlagSet("acalc-engine", flag.ContinueOnError)
	fs.SetOutput(out)
	var path, passwordFile string
	var version bool
	fs.StringVar(&path, "config", "", "TOML start-up settings file")
	fs.StringVar(&c.APIHost, "api-host", c.APIHost, "Local API listener IP address")
	fs.IntVar(&c.APIPort, "api-port", c.APIPort, "API listener port")
	fs.StringVar(&c.AdminHost, "admin-host", c.AdminHost, "Local UI listener IP address")
	fs.IntVar(&c.AdminPort, "admin-port", c.AdminPort, "Admin listener port")
	fs.StringVar(&passwordFile, "admin-password-file", "", "UI password file (overrides admin.password)")
	fs.StringVar(&c.DataDir, "data-dir", c.DataDir, "Settings and request-log directory")
	fs.BoolVar(&version, "version", false, "Print version")
	fs.BoolVar(&version, "V", false, "Print version")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if fs.NArg() > 0 {
		return c, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if version {
		fmt.Fprintln(out, "acalc-engine", Version)
		return c, flag.ErrHelp
	}
	explicit := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	if path == "" {
		p := filepath.Join(exeDir(), "acalc-engine.toml")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			path = p
		}
	}
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return c, err
		}
		f, err := parseConfig(string(b))
		if err != nil {
			return c, fmt.Errorf("%s: %w", path, err)
		}
		c.Source = path
		if !explicit["api-host"] && f.API.Host != nil {
			c.APIHost = *f.API.Host
		}
		if !explicit["api-port"] && f.API.Port != nil {
			c.APIPort = int(*f.API.Port)
		}
		if !explicit["admin-host"] && f.Admin.Host != nil {
			c.AdminHost = *f.Admin.Host
		}
		if !explicit["admin-port"] && f.Admin.Port != nil {
			c.AdminPort = int(*f.Admin.Port)
		}
		relative := func(p string) string {
			if filepath.IsAbs(p) {
				return p
			}
			return filepath.Join(filepath.Dir(path), p)
		}
		if f.Admin.Password != nil {
			c.AdminPassword = *f.Admin.Password
		}
		if !explicit["admin-password-file"] && f.Admin.PasswordFile != nil {
			passwordFile = relative(*f.Admin.PasswordFile)
		}
		if !explicit["data-dir"] && f.Data.Dir != nil {
			c.DataDir = relative(*f.Data.Dir)
		}
	}
	if net.ParseIP(c.APIHost) == nil || net.ParseIP(c.AdminHost) == nil {
		return c, fmt.Errorf("listener hosts must be IP addresses")
	}
	if !net.ParseIP(c.APIHost).IsLoopback() || !net.ParseIP(c.AdminHost).IsLoopback() {
		return c, fmt.Errorf("community listeners must use loopback addresses; use Pro for network access")
	}
	if c.APIPort < 0 || c.APIPort > 65535 || c.AdminPort < 0 || c.AdminPort > 65535 {
		return c, fmt.Errorf("ports must be between 0 and 65535")
	}
	if passwordFile != "" {
		b, err := os.ReadFile(passwordFile)
		if err != nil {
			return c, err
		}
		c.AdminPassword = strings.TrimRight(string(b), "\r\n")
	}
	if c.AdminPassword != "" && (!utf8.ValidString(c.AdminPassword) || strings.ContainsAny(c.AdminPassword, "\r\n")) {
		return c, fmt.Errorf("the UI password must be a single line of UTF-8 text")
	}
	if passwordFile != "" && c.AdminPassword == "" {
		return c, fmt.Errorf("%s: the UI password must not be empty", passwordFile)
	}
	return c, nil
}
