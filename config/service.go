package config

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/supanadit/phpv/domain"
	webidentity "github.com/supanadit/phpv/pkg/webidentity"
)

// Data is the persisted configuration document.
type Data = domain.ConfigData

type ConfigRepository interface {
	Path() string
	Load() (Data, error)
	Save(data Data) error
}

type keyDef struct {
	key  string
	typ  string
	desc string
	get  func(Data) string
	set  func(*Data, string) error
}

func stringKey(key, desc string, get func(Data) string, set func(*Data, string), validate func(string) error) keyDef {
	return keyDef{
		key: key, typ: "string", desc: desc,
		get: get,
		set: func(d *Data, v string) error {
			if v == "" {
				return fmt.Errorf("value for %q must not be empty", key)
			}
			if validate != nil {
				if err := validate(v); err != nil {
					return err
				}
			}
			set(d, v)
			return nil
		},
	}
}

var knownKeys = []keyDef{
	stringKey("cache_dir", "Download cache directory path",
		func(d Data) string { return d.CacheDir },
		func(d *Data, v string) { d.CacheDir = v }, nil),
	{
		key: "concurrency", typ: "int", desc: "Number of parallel build jobs (default: CPU count)",
		get: func(d Data) string {
			if d.Concurrency == 0 {
				return ""
			}
			return strconv.Itoa(d.Concurrency)
		},
		set: func(d *Data, v string) error {
			n, err := parseInt(v)
			if err != nil {
				return fmt.Errorf("value for %q must be an integer: %w", "concurrency", err)
			}
			if n < 1 {
				return fmt.Errorf("value for %q must be positive", "concurrency")
			}
			d.Concurrency = n
			return nil
		},
	},
	stringKey("compiler", "C compiler used for builds (e.g., gcc, clang, zig)",
		func(d Data) string { return d.Compiler },
		func(d *Data, v string) { d.Compiler = v }, nil),
	stringKey("mirror", "PHP download mirror URL",
		func(d Data) string { return d.Mirror },
		func(d *Data, v string) { d.Mirror = v }, nil),
	{
		key: "static_libgcc", typ: "bool", desc: "Statically link libgcc in static builds",
		get: func(d Data) string { return strconv.FormatBool(d.StaticLibGCC) },
		set: func(d *Data, v string) error {
			b, err := parseBool(v)
			if err != nil {
				return fmt.Errorf("value for %q must be true or false: %w", "static_libgcc", err)
			}
			d.StaticLibGCC = b
			return nil
		},
	},
	stringKey("server", "Global default webserver for `phpv server run` (caddy, nginx, apache)",
		func(d Data) string { return d.Server },
		func(d *Data, v string) { d.Server = v },
		func(v string) error {
			if !webidentity.IsValidServerName(v) {
				return fmt.Errorf("invalid server %q (available: %s)", v, strings.Join(webidentity.ServerNames(), ", "))
			}
			return nil
		}),
	stringKey("server_version", "Default webserver version for `phpv server run`",
		func(d Data) string { return d.ServerVersion },
		func(d *Data, v string) { d.ServerVersion = v }, nil),
	stringKey("server_sapi", "Global default PHP SAPI for `phpv server run` (fpm, modphp)",
		func(d Data) string { return d.ServerSAPI },
		func(d *Data, v string) { d.ServerSAPI = v },
		func(v string) error {
			if v != "fpm" && v != "modphp" {
				return fmt.Errorf("invalid SAPI %q (available: fpm, modphp)", v)
			}
			return nil
		}),
	stringKey("thread_safety", "Default Windows PHP thread safety variant (nts, ts)",
		func(d Data) string { return d.ThreadSafety },
		func(d *Data, v string) { d.ThreadSafety = v },
		func(v string) error {
			if v != "nts" && v != "ts" {
				return fmt.Errorf("invalid thread_safety %q (available: nts, ts)", v)
			}
			return nil
		}),
}

func lookupKey(key string) (keyDef, bool) {
	for _, k := range knownKeys {
		if k.key == key {
			return k, true
		}
	}
	return keyDef{}, false
}

type Service struct {
	mu   sync.Mutex
	repo ConfigRepository
	data Data
}

func NewService(repo ConfigRepository) *Service {
	return &Service{repo: repo}
}

func (s *Service) load() error {
	data, err := s.repo.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	s.data = data
	return nil
}

func (s *Service) save() error {
	return s.repo.Save(s.data)
}

func (s *Service) Get(key string) (string, error) {
	def, ok := lookupKey(key)
	if !ok {
		return "", fmt.Errorf("unknown config key: %q (use `phpv config list` to see available keys)", key)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.load(); err != nil {
		return "", err
	}
	return def.get(s.data), nil
}

func (s *Service) Set(key, value string) error {
	def, ok := lookupKey(key)
	if !ok {
		return fmt.Errorf("unknown config key: %q (use `phpv config list` to see available keys)", key)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.load(); err != nil {
		return err
	}
	if err := def.set(&s.data, value); err != nil {
		return err
	}
	return s.save()
}

func (s *Service) List() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.load(); err != nil {
		return nil, err
	}

	lines := make([]string, 0, len(knownKeys))
	for _, k := range knownKeys {
		v := k.get(s.data)
		if v == "" {
			v = "(unset)"
		}
		lines = append(lines, fmt.Sprintf("%-20s %-10s %s", k.key, v, k.desc))
	}
	return lines, nil
}

func parseInt(s string) (int, error) {
	var n int
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("invalid integer: %q", s)
		}
		n = n*10 + int(c-'0')
	}
	return n, nil
}

func parseBool(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "true", "yes", "1", "on":
		return true, nil
	case "false", "no", "0", "off":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean: %q", s)
	}
}
