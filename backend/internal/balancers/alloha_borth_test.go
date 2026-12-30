package balancers

import "testing"

func TestAllohaBorthTransformsMatchPlayerCapture(t *testing.T) {
	const meta = "m4Zk0d5M5j0w4choxydIyB5xEW0UG1XWWEkbJNYxotptN5sl8wB0jP4JYLbOdEUDnTDzHGlWNQRLdSNRONOabMRT"
	const wantE6 = "xTJRZbNMcOYNkOxadNoQ0RtLhdpSdNtRBYNL5b5OodsEMUlDIn8T5DwzxHBGjl0W5EjW00PUyG41wXJWyWmE4k4b"
	const wantBorth = "bExMTUJlRDZIbnN8MTc5ODYwNzkxOHxBaGdjNlo0QW05REtjLWh0d0pPSUdyNGt4R1BwYXNJLW5ybW5mOEo4dks4"

	first := allohaGE(meta)
	gotE6 := allohaGG(first)
	if gotE6 != wantE6 {
		t.Fatalf("gg(gE(meta)) = %q, want %q", gotE6, wantE6)
	}
	got, err := allohaBorthFromMeta(meta)
	if err != nil {
		t.Fatalf("allohaBorthFromMeta: %v", err)
	}
	if got != wantBorth {
		t.Fatalf("borth = %q, want %q", got, wantBorth)
	}
}

func TestAllohaBorthSecondCapture(t *testing.T) {
	const meta = "CBxgZ5VE5Xu6fch5zmZNpZWN2DX2nGWk1GVUtFYxVpFZYlN58wvoGT61cbbOWmUkVTDzHlW0NXNadZRSONNaNMRY"
	const want = "UmNEYUt5RkxNNVF8MTc5ODYwNzgzNHxvalZXNWVoX0ZWN2pGaDhudXFTZ25mRnZ6SGZ6cWY1bkVpb1lCOG5fWVNB"
	got, err := allohaBorthFromMeta(meta)
	if err != nil {
		t.Fatalf("allohaBorthFromMeta: %v", err)
	}
	if got != want {
		t.Fatalf("borth = %q, want %q", got, want)
	}
}

func TestAllohaBorthRejectsInvalidMeta(t *testing.T) {
	if _, err := allohaBorthFromMeta(""); err == nil {
		t.Fatal("empty challenge must fail")
	}
	if _, err := allohaBorthFromMeta("привет"); err == nil {
		t.Fatal("non-ASCII challenge must fail")
	}
	if allohaGE("a") != "a" || allohaGG("a") != "a" || allohaGZ("a") != "a" {
		t.Fatal("single-character transforms must be identity")
	}
}
