package config

import (
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "service.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(writeConfig(t, []byte(`{"serverUrl":"https://fleetcfg.example/"}`)))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ServerURL != "https://fleetcfg.example" ||
		cfg.RequestTimeoutSeconds != 30 || cfg.PollFallbackSeconds != 300 {
		t.Fatal("incorrect defaults")
	}
	for _, path := range []string{cfg.APIKeyFile, cfg.ConfigDir, cfg.ResultsDir, DefaultPath()} {
		if !filepath.IsAbs(path) {
			t.Fatal("default path is not absolute")
		}
	}
	if runtime.GOOS == "windows" {
		if !strings.HasPrefix(cfg.APIKeyFile, filepath.Join(os.Getenv("ProgramData"), "dsc")) {
			t.Fatal("Windows default does not use ProgramData")
		}
	} else if cfg.ConfigDir != "/etc/dsc/config.d" || cfg.ResultsDir != "/var/lib/dsc/results.d" {
		t.Fatal("incorrect Linux defaults")
	}
}

func TestLoadOverrides(t *testing.T) {
	root := t.TempDir()
	expected := Config{
		ServerURL: "http://127.0.0.1:8080", APIKeyFile: filepath.Join(root, "key"),
		ConfigDir: root, ResultsDir: filepath.Join(root, "results"),
		RequestTimeoutSeconds: 1, PollFallbackSeconds: 5,
	}
	data, err := json.Marshal(expected)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(writeConfig(t, data))
	if err != nil || cfg != expected {
		t.Fatal("valid configuration overrides were not retained")
	}
}

func TestLoadUnknownFields(t *testing.T) {
	expected := Defaults()
	expected.ServerURL = "https://fleetcfg.example"
	for _, test := range []struct {
		name  string
		value string
	}{
		{"string", `"ignored"`},
		{"number", `123456789012345678901234567890e9999`},
		{"boolean", `true`},
		{"object", `{"serverUrl":null,"configDir":"relative","nested":{"enabled":true}}`},
		{"array", `["ignored",42,false,{"requestTimeoutSeconds":null},null]`},
		{"null", `null`},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := `{"serverUrl":"https://fleetcfg.example/","futureSetting":` + test.value + `}`
			cfg, err := Load(writeConfig(t, []byte(body)))
			if err != nil {
				t.Fatal(err)
			}
			if cfg != expected {
				t.Fatal("unknown field changed configuration or omitted defaults")
			}
		})
	}
}

func TestLoadMixedKnownAndUnknownFields(t *testing.T) {
	root := t.TempDir()
	expected := Config{
		ServerURL: "https://fleetcfg.example", APIKeyFile: filepath.Join(root, "key"),
		ConfigDir: root, ResultsDir: filepath.Join(root, "results"),
		RequestTimeoutSeconds: 45, PollFallbackSeconds: 600,
	}
	data, err := json.Marshal(expected)
	if err != nil {
		t.Fatal(err)
	}
	body := `{"futureSetting":true,"anotherSetting":{"enabled":true},"deprecatedSetting":null,` + string(data[1:])
	cfg, err := Load(writeConfig(t, []byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	if cfg != expected {
		t.Fatal("unknown fields changed recognized overrides")
	}
}

func TestLoadInvalidRecognizedFieldTypes(t *testing.T) {
	for _, field := range []struct {
		name   string
		values []string
	}{
		{"serverUrl", []string{`null`, `42`, `true`, `{}`, `[]`}},
		{"apiKeyFile", []string{`null`, `42`, `true`, `{}`, `[]`}},
		{"configDir", []string{`null`, `42`, `true`, `{}`, `[]`}},
		{"resultsDir", []string{`null`, `42`, `true`, `{}`, `[]`}},
		{"requestTimeoutSeconds", []string{`null`, `"30"`, `true`, `{}`, `[]`, `1.5`, `1e1`}},
		{"pollFallbackSeconds", []string{`null`, `"300"`, `true`, `{}`, `[]`, `5.5`, `1e2`}},
	} {
		for _, value := range field.values {
			t.Run(field.name+"/"+value, func(t *testing.T) {
				body := `{"futureSetting":null,"` + field.name + `":` + value
				if field.name != "serverUrl" {
					body += `,"serverUrl":"https://fleetcfg.example"`
				}
				if _, err := Load(writeConfig(t, []byte(body+`}`))); err == nil {
					t.Fatal("accepted invalid recognized field")
				}
			})
		}
	}
}

func TestLoadCaseInsensitiveFields(t *testing.T) {
	cfg, err := Load(writeConfig(t, []byte(`{"REGISTRYURL":"https://fleetcfg.example","REQUESTTIMEOUTSECONDS":45}`)))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ServerURL != "https://fleetcfg.example" || cfg.RequestTimeoutSeconds != 45 {
		t.Fatal("case-insensitive fields were not bound")
	}
	for _, body := range []string{
		`{"serverUrl":"https://fleetcfg.example","POLLfallbackSeconds":null}`,
		`{"serverUrl":"https://fleetcfg.example","pollFallbackSeconds":300,"POLLFALLBACKSECONDS":600}`,
	} {
		if _, err := Load(writeConfig(t, []byte(body))); err == nil {
			t.Fatal("accepted null or duplicate case-insensitive field")
		}
	}
}

func TestLoadSizeLimit(t *testing.T) {
	body := `{"serverUrl":"https://fleetcfg.example","futureSetting":""}`
	body = strings.Replace(body, `"futureSetting":""`, `"futureSetting":"`+strings.Repeat("x", (64<<10)-len(body))+`"`, 1)
	if _, err := Load(writeConfig(t, []byte(body))); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(writeConfig(t, []byte(body+" "))); err == nil {
		t.Fatal("accepted oversized configuration with unknown field")
	}
}

func TestInvalidConfiguration(t *testing.T) {
	for _, body := range []string{
		`null`, `[]`, `{}`, `{} {}`, `{"serverUrl":`,
		`{"serverUrl":"https://fleetcfg.example","serverUrl":"https://other.example"}`,
		`{"serverUrl":"https://fleetcfg.example","RegistryUrl":"https://other.example"}`,
		`{"serverUrl":"https://fleetcfg.example","futureSetting":true,"futureSetting":null}`,
		`{"serverUrl":"https://fleetcfg.example","futureSetting":true,"future\u0053etting":null}`,
		`{"serverUrl":"https://fleetcfg.example","futureSetting":{"enabled":true,"enabled":false}}`,
		`{"serverUrl":"https://fleetcfg.example","futureSetting":[{"enabled":true,"enabled":false}]}`,
		`{"serverUrl":"https://fleetcfg.example","futureSetting":[1,]}`,
		`{"serverUrl":"https://fleetcfg.example","futureSetting":null} {}`,
		`{"serverUrl":"https://fleetcfg.example","futureSetting":` + strings.Repeat("[", 130) + `0` + strings.Repeat("]", 130) + `}`,
		"{\"serverUrl\":\"https://fleetcfg.example\",\"futureSetting\":\"\xff\"}",
		`{"serverUrl":"https://fleetcfg.example","pollFallbackSeconds":null}`,
		`{"serverUrl":"https://fleetcfg.example","pollFallbackSeconds":4}`,
		`{"serverUrl":"https://fleetcfg.example","pollFallbackSeconds":3601}`,
		`{"serverUrl":"https://fleetcfg.example","requestTimeoutSeconds":0}`,
		`{"serverUrl":"https://fleetcfg.example","requestTimeoutSeconds":301}`,
		`{"serverUrl":"https://fleetcfg.example","requestTimeoutSeconds":"30"}`,
		`{"serverUrl":"https://fleetcfg.example","configDir":"relative"}`,
		`{"serverUrl":"https://fleetcfg.example","apiKeyFile":""}`,
		`{"serverUrl":"https://fleetcfg.example","resultsDir":null}`,
		strings.Repeat(" ", (64<<10)+1),
	} {
		if _, err := Load(writeConfig(t, []byte(body))); err == nil {
			t.Error("accepted invalid service configuration")
		}
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("accepted missing service configuration")
	}
	path := writeConfig(t, []byte(`{}`))
	data, _ := json.Marshal(map[string]any{"serverUrl": "https://fleetcfg.example", "configDir": path})
	if _, err := Load(writeConfig(t, data)); err == nil {
		t.Error("accepted a regular file as configDir")
	}
}

func TestServerURLPolicyAndPrivacy(t *testing.T) {
	secret := rand.Text()
	for _, test := range []struct {
		url   string
		valid bool
	}{
		{"https://fleetcfg.example.com", true},
		{"http://localhost:8080", true},
		{"http://localhost", true},
		{"http://127.0.0.1:8080", true},
		{"http://[::1]:8080", true},
		{"http://192.168.1.10:8080", true},
		{"http://10.0.0.1", true},
		{"http://172.16.0.1", true},
		{"http://8.8.8.8:8080", true},
		{"http://192.0.2.1", true},
		{"http://[2001:db8::1]:8080", true},
		{"http://fleetcfg.internal", true},
		{"http://fleetcfg.example.com", true},
		{"http://127.0.0.1.example", true},
		{"http://fleetcfg.internal/", true},
		{"ftp://localhost", false},
		{"file://fleetcfg.internal", false},
		{"://" + secret, false},
	} {
		data, _ := json.Marshal(map[string]any{"serverUrl": test.url})
		_, err := Load(writeConfig(t, data))
		if (err == nil) != test.valid {
			t.Errorf("incorrect URL policy result for %s", test.url)
		}
		if err != nil && strings.Contains(err.Error(), secret) {
			t.Error("URL validation leaked a value")
		}
	}
	for _, scheme := range []string{"http", "https"} {
		for _, address := range []string{
			"", "fleetcfg.example:0", "fleetcfg.example:65536", "fleetcfg.example:",
			"fleetcfg.example:invalid", "[::1", "fleetcfg.example/v1",
			"fleetcfg.example/?machineId=" + secret, "fleetcfg.example/?",
			"fleetcfg.example/#" + secret, "fleetcfg.example/#",
			"user:" + secret + "@fleetcfg.example", "fleetcfg.example/%2f",
		} {
			data, _ := json.Marshal(map[string]any{"serverUrl": scheme + "://" + address})
			if _, err := Load(writeConfig(t, data)); err == nil || strings.Contains(err.Error(), secret) {
				t.Error("invalid origin accepted or disclosed a value")
			}
		}
	}
	data, _ := json.Marshal(map[string]any{"serverUrl": "https://fleetcfg.example", "requestTimeoutSeconds": secret, secret: secret})
	_, err := Load(writeConfig(t, data))
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatal("field-type validation was not private")
	}
}

func TestLoadLegacyTransportSettingIgnored(t *testing.T) {
	expected := Defaults()
	expected.ServerURL = "http://fleetcfg.internal:8080"
	for _, value := range []string{`true`, `false`, `null`, `"ignored"`, `42`, `{}`, `[]`} {
		body := `{"serverUrl":"http://fleetcfg.internal:8080","allowInsecureLoopback":` + value + `}`
		cfg, err := Load(writeConfig(t, []byte(body)))
		if err != nil || cfg != expected {
			t.Fatal("obsolete transport setting was not ignored")
		}
	}
}

func TestReadAPIKey(t *testing.T) {
	key := "dscm_" + rand.Text() + "." + rand.Text()
	for _, suffix := range []string{"", "\n", "\r\n"} {
		actual, err := ReadAPIKey(writeConfig(t, []byte(key+suffix)))
		if err != nil || actual != key {
			t.Fatal("could not read machine credential")
		}
	}
	for _, data := range []string{
		"", strings.Replace(key, "dscm_", "dsca_", 1), " " + key, key + "\n\n",
		key + "\nextra", key + "\x00", "dscm_.value", "dscm_id.", strings.Repeat("x", 8193),
	} {
		_, err := ReadAPIKey(writeConfig(t, []byte(data)))
		if err == nil || strings.Contains(err.Error(), key) {
			t.Error("invalid key not rejected privately")
		}
	}
	if _, err := ReadAPIKey(t.TempDir()); err == nil {
		t.Error("accepted a directory as key file")
	}
}

func TestLegacyServerURL(t *testing.T) {
	cfg, err := Load(writeConfig(t, []byte("{\"registryUrl\":\"https://fleetcfg.example/\"}")))
	if err != nil || cfg.ServerURL != "https://fleetcfg.example" {
		t.Fatalf("legacy origin failed to load: %v", err)
	}
	for _, body := range []string{
		"{\"registryUrl\":null}",
		"{\"RegistryURL\":\"https://fleetcfg.example\",\"serverUrl\":\"https://other.example\"}",
	} {
		if _, err := Load(writeConfig(t, []byte(body))); err == nil {
			t.Fatalf("accepted ambiguous or invalid origin: %s", body)
		}
	}
}
