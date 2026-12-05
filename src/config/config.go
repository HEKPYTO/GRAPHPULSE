package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"
)

type File map[string]map[string]string

func Load(path string) (File, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	result := File{}
	section := ""
	scanner := bufio.NewScanner(file)
	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			end := strings.IndexByte(line, ']')
			if end < 0 {
				return nil, fmt.Errorf("line %d: invalid section", lineNumber)
			}
			trailing := strings.TrimSpace(line[end+1:])
			if trailing != "" && !strings.HasPrefix(trailing, "#") {
				return nil, fmt.Errorf("line %d: invalid section", lineNumber)
			}
			section = strings.TrimSpace(line[1:end])
			if !validName(section) {
				return nil, fmt.Errorf("line %d: invalid section name", lineNumber)
			}
			if _, ok := result[section]; !ok {
				result[section] = map[string]string{}
			}
			continue
		}
		equal := strings.IndexByte(line, '=')
		if equal < 0 {
			return nil, fmt.Errorf("line %d: expected key = value", lineNumber)
		}
		key := strings.TrimSpace(line[:equal])
		if !validName(key) {
			return nil, fmt.Errorf("line %d: invalid key", lineNumber)
		}
		if section == "" {
			return nil, fmt.Errorf("line %d: key outside section", lineNumber)
		}
		value, err := parseValue(line[equal+1:], lineNumber)
		if err != nil {
			return nil, err
		}
		result[section][key] = value
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (f File) String(section, key string) string {
	return f[section][key]
}

func (f File) Int(section, key string) int {
	value, err := strconv.Atoi(f.String(section, key))
	if err != nil {
		return 0
	}
	return value
}

func (f File) Float(section, key string) float64 {
	value, err := strconv.ParseFloat(f.String(section, key), 64)
	if err != nil {
		return 0
	}
	return value
}
func (f File) StrictString(section, key string) (string, error) {
	value, ok := f[section][key]
	if !ok || value == "" {
		return "", fmt.Errorf("[%s] %s: value %q is required", section, key, value)
	}
	return value, nil
}

func (f File) StrictInt(section, key string) (int, error) {
	raw, err := f.StrictString(section, key)
	if err != nil {
		return 0, err
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("[%s] %s=%q: invalid integer: %w", section, key, raw, err)
	}
	return value, nil
}

func (f File) StrictFloat(section, key string) (float64, error) {
	raw, err := f.StrictString(section, key)
	if err != nil {
		return 0, err
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("[%s] %s=%q: invalid float: %w", section, key, raw, err)
	}
	return value, nil
}

func (f File) Bool(section, key string) bool {
	value, err := strconv.ParseBool(f.String(section, key))
	if err != nil {
		return false
	}
	return value
}

func (f File) Has(section, key string) bool {
	_, ok := f[section][key]
	return ok
}

func validName(name string) bool {
	if name == "" {
		return false
	}
	return strings.IndexFunc(name, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' && r != '.'
	}) < 0
}

func parseValue(raw string, lineNumber int) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", fmt.Errorf("line %d: empty value", lineNumber)
	}
	if value[0] == '"' || value[0] == '\'' {
		quote := value[0]
		var builder strings.Builder
		for i := 1; i < len(value); i++ {
			char := value[i]
			if char == '\\' && quote == '"' && i+1 < len(value) {
				i++
				switch value[i] {
				case 'n':
					builder.WriteByte('\n')
				case 't':
					builder.WriteByte('\t')
				case 'r':
					builder.WriteByte('\r')
				default:
					builder.WriteByte(value[i])
				}
				continue
			}
			if char == quote {
				rest := strings.TrimSpace(value[i+1:])
				if rest != "" && !strings.HasPrefix(rest, "#") {
					return "", fmt.Errorf("line %d: trailing text after quoted value", lineNumber)
				}
				return builder.String(), nil
			}
			builder.WriteByte(char)
		}
		return "", fmt.Errorf("line %d: unterminated quoted value", lineNumber)
	}
	if comment := strings.IndexByte(value, '#'); comment >= 0 {
		value = strings.TrimSpace(value[:comment])
	}
	if value == "" || strings.ContainsAny(value, "\"'") {
		return "", fmt.Errorf("line %d: invalid scalar value", lineNumber)
	}
	return value, nil
}
