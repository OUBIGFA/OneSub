package media

import "testing"

// Query the real system without installing/removing anything or opening a
// window. An unknown subtype must not inherit another decoder's availability.
func TestSystemVideoDecoderAvailability(t *testing.T) {
	present, err := SystemVideoDecoderAvailable("h264")
	if err != nil || !present {
		t.Fatal("the baseline Windows H264 decoder was not enumerated", present, err)
	}
	if present, err := systemVideoDecoderAvailable(0); err != nil || present {
		t.Fatal("an unknown video subtype matched an installed decoder", present, err)
	}
	for _, codec := range []string{"hevc", "av1", "vp9"} {
		present, err := SystemVideoDecoderAvailable(codec)
		if err != nil {
			t.Fatal(codec, err)
		}
		t.Logf("%s decoder available: %t", codec, present)
	}
}
