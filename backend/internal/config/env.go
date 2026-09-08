package config

import (
	"bufio"
	"os"
	"strings"
)

const envFileEnv = "ENV_FILE"

const defaultEnvFile = ".env"

// loadEnvFile fills the process environment from a KEY=VALUE file so that local
// runs pick up secrets without exporting them by hand. Variables that are
// already set win: the real environment always beats the file.
func loadEnvFile() error {
	path := defaultEnvFile
	if custom := os.Getenv(envFileEnv); custom != "" {
		path = custom
	}

	// #nosec G703 -- the path comes from the operator via ENV_FILE, never from a request.
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer func() { _ = file.Close() }()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		key, value, ok := parseEnvLine(scanner.Text())
		if !ok {
			continue
		}
		if _, set := os.LookupEnv(key); set {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return err
		}
	}

	return scanner.Err()
}

func parseEnvLine(line string) (key, value string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}

	line = strings.TrimPrefix(line, "export ")

	key, value, found := strings.Cut(line, "=")
	if !found {
		return "", "", false
	}

	key = strings.TrimSpace(key)
	if key == "" {
		return "", "", false
	}

	value = strings.TrimSpace(value)
	if len(value) >= 2 {
		if (value[0] == '"' && value[len(value)-1] == '"') ||
			(value[0] == '\'' && value[len(value)-1] == '\'') {
			value = value[1 : len(value)-1]
		}
	}

	return key, value, true
}
