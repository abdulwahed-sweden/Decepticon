package updater

import "testing"

func TestBinaryAssetName(t *testing.T) {
	for _, tc := range []struct {
		goos, goarch, want string
	}{
		{"windows", "amd64", "hirbaa-windows-amd64.exe"},
		{"windows", "arm64", "hirbaa-windows-arm64.exe"},
		{"linux", "amd64", "hirbaa-linux-amd64"},
		{"linux", "arm64", "hirbaa-linux-arm64"},
		{"darwin", "amd64", "hirbaa-darwin-amd64"},
		{"darwin", "arm64", "hirbaa-darwin-arm64"},
	} {
		t.Run(tc.goos+"/"+tc.goarch, func(t *testing.T) {
			if got := binaryAssetName(tc.goos, tc.goarch); got != tc.want {
				t.Fatalf("asset = %q, want published name %q", got, tc.want)
			}
		})
	}
}
