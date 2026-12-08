package generation

import "testing"

func TestDeriveImageOperation(t *testing.T) {
	if got := DeriveImageOperation(0); got != "text_to_image" {
		t.Fatalf("DeriveImageOperation(0) = %q, want text_to_image", got)
	}
	if got := DeriveImageOperation(2); got != "image_to_image" {
		t.Fatalf("DeriveImageOperation(2) = %q, want image_to_image", got)
	}
}
