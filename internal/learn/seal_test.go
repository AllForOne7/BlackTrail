package learn

import (
	"bytes"
	"testing"
)

func TestSealedAnswer(t *testing.T) {
	key, other := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	sealed, err := SealAnswer(key, 7, "  ICE{Ünïcöde} ")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("ICE{")) {
		t.Fatal("the answer is readable in the stored value")
	}
	if got, err := OpenAnswer(key, 7, sealed); err != nil || got != "ICE{Ünïcöde}" {
		t.Fatalf("opened %q, %v", got, err)
	}
	if _, err := OpenAnswer(other, 7, sealed); err == nil {
		t.Error("another key opened the answer")
	}
	if _, err := OpenAnswer(key, 8, sealed); err == nil {
		t.Error("the value of one question opened as another")
	}
	if again, _ := SealAnswer(key, 7, "ICE{Ünïcöde}"); bytes.Equal(again, sealed) {
		t.Error("the same answer is stored as the same bytes")
	}
}
