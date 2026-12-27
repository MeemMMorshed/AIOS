package config

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Secret supports environment values or Docker-style mounted secret files.
// Errors identify the setting, never its value or file path.
func Secret(name string) (string, error) {
	value, direct := os.LookupEnv(name)
	path, file := os.LookupEnv(name + "_FILE")
	if direct && file {
		return "", fmt.Errorf("configure only one of %s and %s_FILE", name, name)
	}
	if file {
		f, err := os.Open(path)
		if err != nil {
			return "", fmt.Errorf("cannot read %s_FILE", name)
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, 4097))
		if err != nil || len(b) > 4096 {
			return "", fmt.Errorf("invalid %s_FILE", name)
		}
		value = string(b)
	}
	if len(value) > 4096 {
		return "", fmt.Errorf("%s exceeds size limit", name)
	}
	return strings.TrimSpace(value), nil
}
