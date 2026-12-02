package ota

import (
	"strings"
	"testing"
)

func TestSelectRelease(t *testing.T) {
	q := CheckInput{Hardware: Hardware{BoardModel: "board", ChipModel: "chip", HWRev: "v2"}, FirmwareVersion: "1.0.0"}
	r := Release{BuildNumber: 1, Hardware: q.Hardware, FirmwareVersion: "1.2.0-beta.2", PublishStatus: "published"}
	generic := r
	generic.HWRev = ""
	generic.FirmwareVersion = "9.0.0"
	canary := r
	canary.PublishStatus = "canary"
	canary.Allowlist = []string{"allowed"}
	canary.FirmwareVersion = "1.1.0"
	newer := r
	newer.FirmwareVersion = "1.2.0-beta.10"
	for _, tc := range []struct{ id, want string }{{"allowed", "1.1.0"}, {"other", "1.2.0-beta.10"}} {
		got := selectRelease(tc.id, q, []Release{generic, r, canary, newer})
		if got == nil || got.FirmwareVersion != tc.want {
			t.Fatalf("%s: got %+v", tc.id, got)
		}
	}
	for _, change := range []func(*Release){func(r *Release) { r.FirmwareFamily = "repo" }, func(r *Release) { r.MinFromVersion = "2.0.0" }, func(r *Release) { r.FirmwareVersion = "0.9.0" }, func(r *Release) { r.PublishStatus = "offline" }, func(r *Release) { r.ChipModel = "other" }} {
		x := r
		change(&x)
		if selectRelease("id", q, []Release{x}) != nil {
			t.Fatalf("ineligible %+v", x)
		}
	}
}

func TestReleaseRequiresValidArtifact(t *testing.T) {
	r := Release{BuildNumber: 1, Hardware: Hardware{BoardModel: " BOARD ", ChipModel: " Chip ", FirmwareFamily: " Team/repo "}, FirmwareVersion: "1.0.0", Size: 10, DownloadURL: "https://cdn.example.test/a", SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	if err := r.Validate(); err != nil || r.BoardModel != "board" || r.ChipModel != "chip" || r.FirmwareFamily != "Team/repo" {
		t.Fatalf("%+v %v", r, err)
	}
	// Include the scheme, host and multibyte path in the device buffer budget.
	base := "https://cdn.test/钛"
	boundary := r
	boundary.DownloadURL = base + strings.Repeat("a", 255-len(base))
	if boundary.Validate() != nil {
		t.Fatal("rejected 255-byte download URL")
	}
	boundary.DownloadURL += "b"
	if boundary.Validate() == nil {
		t.Fatal("accepted 256-byte download URL")
	}
	zero := r
	zero.BuildNumber = 0
	if zero.Validate() == nil {
		t.Fatal("accepted build zero")
	}
	for _, url := range []string{"ftp://cdn.test/a", "http://user@cdn.test/a", "https://user@cdn.test/a", "/a", "https://cdn.test/a b", "https://"} {
		bad := r
		bad.DownloadURL = url
		if bad.Validate() == nil {
			t.Errorf("accepted %s", url)
		}
	}
	for _, v := range []string{"1.0", "v1.0.0", "01.2.3", "1.2.3-beta.01"} {
		bad := r
		bad.FirmwareVersion = v
		if bad.Validate() == nil {
			t.Errorf("accepted %s", v)
		}
	}
}

func TestLateReports(t *testing.T) {
	state := StatusReport{ReleaseID: "a", TargetVersion: "2.0.0", Status: "verifying", Progress: 99}
	for _, r := range []StatusReport{{ReleaseID: "a", Status: "downloading", Progress: 90}, {ReleaseID: "a", Status: "verifying", Progress: 75}, {ReleaseID: "older", TargetVersion: "1.9.0", Status: "succeeded"}} {
		if r.Advances(state) {
			t.Fatal(r)
		}
	}
	state.Status = "failed"
	if !(StatusReport{ReleaseID: "a", Status: "downloading"}).Advances(state) {
		t.Fatal("retry rejected")
	}
}

func TestLargeNumericVersions(t *testing.T) {
	q := CheckInput{Hardware: Hardware{BoardModel: "board", ChipModel: "chip"}, FirmwareVersion: "1.0.0-90000000000000000000"}
	r := Release{BuildNumber: 1, Hardware: q.Hardware, FirmwareVersion: "1.0.0-100000000000000000000", PublishStatus: "published"}
	if got := selectRelease("id", q, []Release{r}); got == nil {
		t.Fatal("larger numeric prerelease was not selected")
	}
	q.FirmwareVersion, r.FirmwareVersion = r.FirmwareVersion, q.FirmwareVersion
	if got := selectRelease("id", q, []Release{r}); got != nil {
		t.Fatal("downgrade to smaller numeric prerelease was offered")
	}
	r.FirmwareVersion = "1.18446744073709551616.0"
	if got := selectRelease("id", q, []Release{r}); got == nil {
		t.Fatal("valid minor number above uint64 limit was ignored")
	}
}

func TestFirmwareURLRejectsUnicodeControl(t *testing.T) {
	if ValidDownloadURL("https://cdn.example.test/firm\u0080ware") {
		t.Fatal("accepted a control character in the download URL")
	}
}

func TestSelectReleaseBuildOrder(t *testing.T) {
	current := uint32(109)
	q := CheckInput{FirmwareVersion: "2.0.0", BuildNumber: &current}
	release := Release{FirmwareVersion: "2.0.0", PublishStatus: "published"}
	for _, tc := range []struct {
		v        string
		build    uint32
		reported *uint32
		want     bool
	}{
		{"2.0.0", 110, &current, true}, {"2.0.0", 109, &current, false}, {"2.0.0", 108, &current, false},
		{"2.0.0+other", 110, &current, true}, {"1.9.9", 200, &current, false}, {"2.0.1", 1, &current, true},
		{"2.0.0", 110, nil, false}, {"2.0.1", 0, nil, false}, {"2.0.1", 1, nil, true},
	} {
		q.BuildNumber = tc.reported
		release.FirmwareVersion, release.BuildNumber = tc.v, tc.build
		if got := selectRelease("id", q, []Release{release}); (got != nil) != tc.want {
			t.Errorf("version %s build %d reported %v: got %v", tc.v, tc.build, tc.reported, got)
		}
	}
	q.BuildNumber = &current
	release.FirmwareVersion, release.BuildNumber = "2.0.0", 110
	later := release
	later.BuildNumber++
	for _, pair := range [][]Release{{release, later}, {later, release}} {
		if got := selectRelease("id", q, pair); got == nil || got.BuildNumber != 111 {
			t.Errorf("selected %v", got)
		}
	}
}

func TestRetryLowerBuildAfterFailure(t *testing.T) {
	higher, lower := uint32(113), uint32(112)
	previous := StatusReport{ReleaseID: "a", TargetVersion: "2.0.0", TargetBuildNumber: &higher}
	next := StatusReport{ReleaseID: "b", TargetVersion: "2.0.0", TargetBuildNumber: &lower, Status: "downloading"}
	for _, tc := range []struct {
		status string
		want   bool
	}{{"failed", true}, {"rolled_back", true}, {"downloading", false}, {"succeeded", false}} {
		previous.Status = tc.status
		if next.Advances(previous) != tc.want {
			t.Errorf("previous %s: want %t", tc.status, tc.want)
		}
	}
}
