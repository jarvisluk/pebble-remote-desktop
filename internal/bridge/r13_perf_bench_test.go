package bridge

import (
	"bytes"
	"io"
	"strconv"
	"testing"

	"github.com/jarvisluk/pebble-kit/autofill"
	"github.com/jarvisluk/pebble-kit/vault"
)

func TestR13ReadProxyRequestBodySmallAndLarge(t *testing.T) {
	small := []byte(`{"itemId":"item-1","mode":"user_pass"}`)
	gotSmall, err := readProxyRequestBody(bytes.NewReader(small), maxVaultProxyBodyBytes)
	if err != nil {
		t.Fatalf("small read error: %v", err)
	}
	if !bytes.Equal(gotSmall, small) {
		t.Fatalf("small mismatch: got %q want %q", gotSmall, small)
	}

	large := bytes.Repeat([]byte("abcdefgh"), 200) // 1600 bytes > 512 stack buf
	gotLarge, err := readProxyRequestBody(bytes.NewReader(large), maxVaultProxyBodyBytes)
	if err != nil {
		t.Fatalf("large read error: %v", err)
	}
	if !bytes.Equal(gotLarge, large) {
		t.Fatalf("large mismatch: len=%d want=%d", len(gotLarge), len(large))
	}
}

func TestR13VaultItemsToDescriptorsIsolation(t *testing.T) {
	items := []vault.ItemSummary{
		{
			ID:       "1",
			Title:    "GitHub",
			Hosts:    []string{"github.com", "api.github.com"},
			Tags:     []string{"work", "dev"},
			Username: "alice",
		},
		{
			ID:       "2",
			Title:    "AWS",
			Hosts:    []string{"console.aws.amazon.com"},
			Tags:     []string{"cloud"},
			Username: "root",
		},
	}
	descs := VaultItemsToDescriptors(items)
	if len(descs) != 2 {
		t.Fatalf("expected 2 descriptors, got %d", len(descs))
	}
	// Verify defensive copy & 3-index slice cap isolation (appending to descs[0].Hosts must NOT overwrite descs[0].Tags or descs[1].Hosts).
	descs[0].Hosts = append(descs[0].Hosts, "mutated.example")
	if len(items[0].Hosts) != 2 || descs[0].Tags[0] != "work" || descs[1].Hosts[0] != "console.aws.amazon.com" {
		t.Fatalf("slab isolation violated: items=%+v descs=%+v", items, descs)
	}
}

func TestR13FormatFrameFlightKey(t *testing.T) {
	got := formatFrameFlightKey("host:predator-a0c1", 1920, 75)
	want := "host:predator-a0c1|1920|75"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func BenchmarkR13ReadProxyRequestBody(b *testing.B) {
	smallPayload := []byte(`{"itemId":"item-42","mode":"user_pass","focus":{"app":"Chrome","url":"https://github.com/login"}}`)
	b.Run("LegacyIOReadAll_Small", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out, err := io.ReadAll(io.LimitReader(bytes.NewReader(smallPayload), maxVaultProxyBodyBytes))
			if err != nil || len(out) != len(smallPayload) {
				b.Fatal(err)
			}
		}
	})
	b.Run("R13StackBuf_Small", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out, err := readProxyRequestBody(bytes.NewReader(smallPayload), maxVaultProxyBodyBytes)
			if err != nil || len(out) != len(smallPayload) {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkR13FormatFrameFlightKey(b *testing.B) {
	target := "host:predator-a0c1"
	b.Run("LegacyConcatItoa", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = target + "|" + strconv.Itoa(1920) + "|" + strconv.Itoa(75)
		}
	})
	b.Run("R13StackAppendInt", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			_ = formatFrameFlightKey(target, 1920, 75)
		}
	})
}

func BenchmarkR13VaultItemsToDescriptors(b *testing.B) {
	items := make([]vault.ItemSummary, 64)
	for i := range items {
		items[i] = vault.ItemSummary{
			ID:       "item-" + strconv.Itoa(i),
			Kind:     "login",
			Title:    "Service " + strconv.Itoa(i),
			Hosts:    []string{"app" + strconv.Itoa(i) + ".example.com", "auth.example.com"},
			Tags:     []string{"prod", "team"},
			Username: "user@example.com",
		}
	}

	legacyConvert := func(items []vault.ItemSummary) []autofill.CredentialDescriptor {
		out := make([]autofill.CredentialDescriptor, 0, len(items))
		for i := range items {
			it := &items[i]
			var hosts []string
			if len(it.Hosts) > 0 {
				hosts = make([]string, len(it.Hosts))
				copy(hosts, it.Hosts)
			}
			var tags []string
			if len(it.Tags) > 0 {
				tags = make([]string, len(it.Tags))
				copy(tags, it.Tags)
			}
			out = append(out, autofill.CredentialDescriptor{
				ID:           it.ID,
				Kind:         it.Kind,
				Subkind:      it.Subkind,
				Title:        it.Title,
				Subtitle:     it.Subtitle,
				URL:          it.URL,
				Hosts:        hosts,
				Username:     it.Username,
				TargetNodeID: it.TargetNodeID,
				HasTOTP:      it.HasTOTP,
				Tags:         tags,
				AutoApprove:  it.AutoApprove,
				UsageCount:   it.UsageCount,
				LastUsedAt:   it.LastUsedAt,
			})
		}
		return out
	}

	b.Run("LegacyPerItemSliceAllocs", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out := legacyConvert(items)
			if len(out) != 64 {
				b.Fatal("unexpected len")
			}
		}
	})

	b.Run("R13ContiguousSlab", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			out := VaultItemsToDescriptors(items)
			if len(out) != 64 {
				b.Fatal("unexpected len")
			}
		}
	})
}
