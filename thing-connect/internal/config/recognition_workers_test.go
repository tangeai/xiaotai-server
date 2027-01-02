package config

import (
	"os"
	"path/filepath"
	"testing"

	"thing-connect/internal/recognition"
)

func TestRecognitionWorkersYAML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	load := func(fields string) (*Config, error) {
		t.Helper()
		if err := os.WriteFile(path, []byte("jwt_secret: test-secret\n"+fields+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		return LoadFile(path)
	}
	for fields, want := range map[string]RecognitionWorkersCfg{
		"recognition: {api_key: fixture}":                      {4, 4, 4},
		"recognition_workers: {fast: 0, async: 0, vision: 0}":  {4, 4, 4},
		"recognition_workers: {async: 3}":                      {4, 3, 4},
		"recognition_workers: {fast: 1, async: 8, vision: 64}": {1, 8, 64},
	} {
		cfg, err := load(fields)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.RecognitionWorkers != want {
			t.Errorf("%q: got %+v, want %+v", fields, cfg.RecognitionWorkers, want)
		}
	}
	for _, pool := range []string{"fast", "async", "vision"} {
		for _, value := range []string{"-1", "65", "1.5"} {
			if _, err := load("recognition_workers: {" + pool + ": " + value + "}"); err == nil {
				t.Errorf("accepted %s=%s", pool, value)
			}
		}
	}
	for _, fields := range []string{"recognition_workers: {fasst: 3}", "recognition: {workers: 3}"} {
		if _, err := load(fields); err == nil {
			t.Errorf("accepted %q", fields)
		}
	}
	if _, err := recognition.DecodeConfig([]byte(`{"base_url":"https://example.org","tts_url":"https://example.org","tts_model":"tts","recognition_workers":{"fast":3}}`)); err == nil {
		t.Error("startup workers leaked into recognition.models")
	}
}
