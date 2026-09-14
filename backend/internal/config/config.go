package config

import (
	"fmt"
	"os"
	"strings"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
)

// #nosec G101 -- this is the name of an environment variable, not a key.
const apiKeyEnv = "OPENAI_API_KEY"

const jwtSecretEnv = "JWT_SECRET"

// #nosec G101 -- this is the name of an environment variable, not a key.
const encryptionKeyEnv = "ENCRYPTION_KEY"

const (
	configFilePath = "internal/config/config.yaml"

	configPathEnv = "CONFIG_PATH"

	envPrefix = "BAI_"
)

func Load() (*Config, error) {
	if err := loadEnvFile(); err != nil {
		return nil, fmt.Errorf("error loading env file: %w", err)
	}

	path := configFilePath
	if custom := os.Getenv(configPathEnv); custom != "" {
		path = custom
	}

	k := koanf.New(".")
	if err := k.Load(file.Provider(path), yaml.Parser()); err != nil {
		return nil, fmt.Errorf("error loading file: %w", err)
	}

	envProvider := env.Provider(envPrefix, ".", func(key string) string {
		key = strings.ToLower(strings.TrimPrefix(key, envPrefix))
		return strings.ReplaceAll(key, "__", ".")
	})
	if err := k.Load(envProvider, nil); err != nil {
		return nil, fmt.Errorf("error loading environment: %w", err)
	}

	var cfg Config
	unmarshalConf := koanf.UnmarshalConf{Tag: "yaml"}
	if err := k.UnmarshalWithConf("", &cfg, unmarshalConf); err != nil {
		return nil, fmt.Errorf("error unmarshalling: %w", err)
	}

	if key := os.Getenv(apiKeyEnv); key != "" {
		cfg.OpenAI.APIKey = key
	}
	if secret := os.Getenv(jwtSecretEnv); secret != "" {
		cfg.Auth.JWTSecret = secret
	}
	if key := os.Getenv(encryptionKeyEnv); key != "" {
		cfg.Auth.EncryptionKey = key
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}

	return &cfg, nil
}

const minJWTSecretLen = 32

// knownWeakSecrets are placeholders that shipped with the repository. Signing
// tokens with one of them means anyone holding the source can mint a session
// for any user, so refuse to start instead of failing quietly.
var knownWeakSecrets = map[string]struct{}{
	"change-me-in-production": {},
	"secret":                  {},
	"changeme":                {},
}

func (c *Config) validate() error {
	secret := c.Auth.JWTSecret

	if secret == "" {
		return fmt.Errorf("%s is not set: generate one and put it in .env", jwtSecretEnv)
	}
	if _, weak := knownWeakSecrets[secret]; weak {
		return fmt.Errorf("%s is a placeholder value: replace it with a real secret", jwtSecretEnv)
	}
	if c.App.Env != envDev && len(secret) < minJWTSecretLen {
		return fmt.Errorf(
			"%s is too short for %s: need at least %d characters, got %d",
			jwtSecretEnv, c.App.Env, minJWTSecretLen, len(secret),
		)
	}

	return nil
}

const envDev = "dev"

func (o OpenAI) Enabled() bool {
	return o.APIKey != "" && o.Model != ""
}

// LightModel is the model for work nobody reads, falling back to the dialogue
// one.
//
// The fallback is the point. An operator who overrides the model through
// BAI_OPENAI__MODEL and knows nothing about this setting gets one model
// everywhere, exactly as before — rather than a config.yaml default quietly
// pinning half the system to a model they did not choose.
// LightEndpoint is the endpoint for the light model, falling back to the main one.
func (o OpenAI) LightEndpoint() string {
	if o.EndpointLight != "" {
		return o.EndpointLight
	}
	return o.Endpoint
}

func (o OpenAI) LightModel() string {
	if o.ModelLight != "" {
		return o.ModelLight
	}
	return o.Model
}

func (db Database) URL() string {
	return fmt.Sprintf(
		"postgres://%s:%s@%s:%d/%s?sslmode=%s",
		db.User, db.Password, db.Host, db.Port, db.Name, db.Mode,
	)
}

type Config struct {
	Name     string   `yaml:"name"`
	App      App      `yaml:"app"`
	Database Database `yaml:"database"`
	Search   Search   `yaml:"search"`
	OpenAI   OpenAI   `yaml:"openai"`
	Auth     Auth     `yaml:"auth"`
}

type Auth struct {
	JWTSecret string `yaml:"jwt_secret"`

	// EncryptionKey protects the credentials shops give us for their own
	// databases. Without it connecting a database is refused rather than
	// stored in the clear.
	EncryptionKey string `yaml:"encryption_key"`

	CookieSecure bool `yaml:"cookie_secure"`
}

type OpenAI struct {
	APIKey string `yaml:"api_key"`

	// Model answers the buyer: the planner that decides what goes in the
	// basket, and the consultation that answers the question. Both are read
	// word for word by a person deciding what to put on their face, and both
	// are one call per turn — the place where a better model is worth paying
	// for.
	Model string `yaml:"model"`

	// ModelLight does the machinery: guessing which column of a shop's price
	// list is the price, folding a catalogue into product types, judging
	// whether a match belongs in a group, writing the nightly digest.
	//
	// Split off from Model because these run over a whole catalogue rather
	// than over one turn, and nobody is reading the sentence they produce —
	// the output is a field name or a verdict. Paying dialogue rates to have
	// something clever decide that "СТОИМОСТЬ" means price is money spent
	// where the buyer cannot see it.
	//
	// Empty falls back to Model, so a deployment that never heard of this
	// setting behaves exactly as it did.
	ModelLight string `yaml:"model_light"`

	Endpoint string `yaml:"endpoint"`

	// EndpointLight is where the machinery (profiler, chooser, digest) talks
	// to; empty means the same as Endpoint. Split so a slow local model can
	// answer buyers while background batches keep going to the paid API
	// instead of queueing in front of the chat.
	EndpointLight string `yaml:"endpoint_light"`

	// Temperature keeps one prompt answering the same way twice. The default
	// of 1.0 made the planner unreliable in a way that looked like a bug in
	// the shop: the same request produced five items, then three, then none.
	Temperature float64 `yaml:"temperature"`

	TimeoutSeconds     int `yaml:"timeout_seconds"`
	RateLimitPerMinute int `yaml:"rate_limit_per_minute"`
}

type App struct {
	Name     string `yaml:"name"`
	Host     string `yaml:"host"`
	Port     string `yaml:"port"`
	Version  string `yaml:"version"`
	LogLevel string `yaml:"log_level"`
	Env      string `yaml:"env"`
}

type Database struct {
	Host     string `yaml:"host"`
	Port     uint16 `yaml:"port"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	Name     string `yaml:"name"`
	Mode     string `yaml:"sslmode"`
}

type Search struct {
	DefaultLimit int32 `yaml:"default_limit"`
	MaxLimit     int32 `yaml:"max_limit"`
	MaxTerms     int   `yaml:"max_terms"`
	MissBuffer   int   `yaml:"miss_buffer"`
}
