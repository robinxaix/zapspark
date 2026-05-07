package apikey

import (
	"context"
	"testing"
)

func TestGenerate(t *testing.T) {
	fullKey, keyHash, err := Generate()
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	// Check prefix
	if len(fullKey) < 3 || fullKey[:3] != KeyPrefix {
		t.Errorf("Generate() key = %v, want prefix %v", fullKey, KeyPrefix)
	}

	// Check hash is not empty
	if keyHash == "" {
		t.Error("Generate() keyHash is empty")
	}

	// Check hash is hex
	for _, c := range keyHash {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			t.Errorf("Generate() keyHash contains non-hex character: %c", c)
			break
		}
	}
}

func TestGenerateUniqueness(t *testing.T) {
	keys := make(map[string]bool)
	hashes := make(map[string]bool)

	// Generate 100 keys and check uniqueness
	for i := 0; i < 100; i++ {
		fullKey, keyHash, err := Generate()
		if err != nil {
			t.Fatalf("Generate() error = %v", err)
		}

		if keys[fullKey] {
			t.Errorf("Generate() produced duplicate key: %v", fullKey)
		}
		if hashes[keyHash] {
			t.Errorf("Generate() produced duplicate hash: %v", keyHash)
		}

		keys[fullKey] = true
		hashes[keyHash] = true
	}
}

func TestHashKey(t *testing.T) {
	key := "zf_test123"
	hash1 := HashKey(key)
	hash2 := HashKey(key)

	// Same key should produce same hash
	if hash1 != hash2 {
		t.Errorf("HashKey() not deterministic: %v != %v", hash1, hash2)
	}

	// Different keys should produce different hashes
	key2 := "zf_test456"
	hash3 := HashKey(key2)
	if hash1 == hash3 {
		t.Errorf("HashKey() collision: %v and %v have same hash", key, key2)
	}
}

func TestManager_Create_NoDB(t *testing.T) {
	m := NewManager(nil)
	ctx := context.Background()

	_, _, err := m.Create(ctx, "team-123", "test-key", KeyTypeSecret)
	if err == nil {
		t.Error("Create() should fail with nil database")
	}
}

func TestManager_Validate_NoDB(t *testing.T) {
	m := NewManager(nil)
	ctx := context.Background()

	_, err := m.Validate(ctx, "zf_test123")
	if err == nil {
		t.Error("Validate() should fail with nil database")
	}
}

func TestManager_Validate_InvalidFormat(t *testing.T) {
	m := NewManager(nil)
	ctx := context.Background()

	tests := []string{
		"",           // empty
		"invalid",    // no prefix
		"sk_test",    // wrong prefix
		"zf",         // prefix only
	}

	for _, key := range tests {
		_, err := m.Validate(ctx, key)
		if err == nil {
			t.Errorf("Validate(%q) should fail with invalid format", key)
		}
	}
}

func TestManager_Revoke_NoDB(t *testing.T) {
	m := NewManager(nil)
	ctx := context.Background()

	err := m.Revoke(ctx, "key-123")
	if err == nil {
		t.Error("Revoke() should fail with nil database")
	}
}

func TestManager_List_NoDB(t *testing.T) {
	m := NewManager(nil)
	ctx := context.Background()

	_, err := m.List(ctx, "team-123")
	if err == nil {
		t.Error("List() should fail with nil database")
	}
}
