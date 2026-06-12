package secret

import (
	"strings"
	"testing"
)

const yamlDoc = `app:
  name: shop-web
database:
  host: db.internal
  password: s3cr3t
  user: shop
cache:
  redis_url: redis://x
api_token: tok_123
`

func TestDetectYAML(t *testing.T) {
	paths := Detect(yamlDoc, "yaml")
	want := map[string]bool{"database.password": true, "api_token": true}
	if len(paths) != len(want) {
		t.Fatalf("detected %v, want keys of %v", paths, want)
	}
	for _, p := range paths {
		if !want[p] {
			t.Errorf("unexpected secret path %q", p)
		}
	}
}

func TestMaskYAML(t *testing.T) {
	masked := MaskContent(yamlDoc, "yaml", []string{"database.password"})
	if strings.Contains(masked, "s3cr3t") {
		t.Error("password not masked")
	}
	if strings.Contains(masked, "tok_123") {
		t.Error("api_token not masked")
	}
	if !strings.Contains(masked, "name: shop-web") {
		t.Error("non-secret field altered")
	}
	if !strings.Contains(masked, "password: "+Mask) {
		t.Errorf("mask format wrong:\n%s", masked)
	}
}

const envDoc = `DB_HOST=db.internal
DB_PASSWORD=p@ss
API_TOKEN=tok_live_1
LOG_LEVEL=info
# comment line
`

func TestDetectEnv(t *testing.T) {
	paths := Detect(envDoc, "env")
	want := map[string]bool{"DB_PASSWORD": true, "API_TOKEN": true}
	if len(paths) != len(want) {
		t.Fatalf("detected %v", paths)
	}
	for _, p := range paths {
		if !want[p] {
			t.Errorf("unexpected %q", p)
		}
	}
}

func TestMaskEnv(t *testing.T) {
	masked := MaskContent(envDoc, "env", nil)
	if strings.Contains(masked, "p@ss") || strings.Contains(masked, "tok_live_1") {
		t.Errorf("secrets leaked:\n%s", masked)
	}
	if !strings.Contains(masked, "DB_HOST=db.internal") {
		t.Error("non-secret line altered")
	}
	if !strings.Contains(masked, "LOG_LEVEL=info") {
		t.Error("LOG_LEVEL should not be masked")
	}
}
