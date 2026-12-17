package profile

import "testing"

func TestBatch3NamesReturnsCopy(t *testing.T) {
	got := Names()
	if len(got) != 3 || got[0] != "lite" || got[1] != "standard" || got[2] != "full" {
		t.Fatalf("Names() = %v", got)
	}
	got[0] = "tampered"
	got = append(got, "extra")
	again := Names()
	if len(again) != 3 || again[0] != "lite" {
		t.Fatalf("Names() leaked backing array: %v", again)
	}
}

func TestBatch3GetReturnsValueCopy(t *testing.T) {
	p, err := Get("lite")
	if err != nil {
		t.Fatal(err)
	}
	p.Label = "tampered"
	again, err := Get("lite")
	if err != nil || again.Label == "tampered" {
		t.Fatalf("Get() leaked shared state: %+v, err=%v", again, err)
	}
}
