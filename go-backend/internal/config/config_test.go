package config

import "testing"

func TestLoadRequiresDatabaseAndFirebaseProject(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("FIREBASE_PROJECT_ID", "")
	t.Setenv("ALLOWED_ORIGINS", "http://localhost:5173")
	if _, err := Load(); err == nil {
		t.Fatal("expected missing DATABASE_URL to fail")
	}
	t.Setenv("DATABASE_URL", "postgres://localhost/boxbound")
	if _, err := Load(); err == nil {
		t.Fatal("expected missing Firebase project to fail")
	}
}

func TestLoadParsesOrigins(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://localhost/boxbound")
	t.Setenv("FIREBASE_PROJECT_ID", "boxbound-test")
	t.Setenv("ALLOWED_ORIGINS", " http://localhost:5173, https://boxbound.example ")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.AllowedOrigins) != 2 || cfg.AllowedOrigins[0] != "http://localhost:5173" {
		t.Fatalf("unexpected origins: %#v", cfg.AllowedOrigins)
	}
}
