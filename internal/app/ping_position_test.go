package app

import "testing"

func TestPingPositionPreview(t *testing.T) {
	ClearPingPositionPreview()
	t.Cleanup(ClearPingPositionPreview)
	if ReadPingPositionPreview() != nil {
		t.Fatal("unexpected preview")
	}
	if err := PreviewPingPosition(PingPosition{X: 1001, Y: 0}); err == nil {
		t.Fatal("invalid position accepted")
	}
	want := PingPosition{X: 230, Y: 800}
	if err := PreviewPingPosition(want); err != nil {
		t.Fatal(err)
	}
	got := ReadPingPositionPreview()
	if got == nil || *got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
	got.X = 0
	if again := ReadPingPositionPreview(); again == nil || *again != want {
		t.Fatal("preview escaped by reference")
	}
	ClearPingPositionPreview()
	if ReadPingPositionPreview() != nil {
		t.Fatal("preview not cleared")
	}
}
