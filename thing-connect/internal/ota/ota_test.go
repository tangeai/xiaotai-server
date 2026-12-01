package ota

import "testing"

func TestSelectRelease(t *testing.T) {
	q := CheckInput{Hardware: Hardware{BoardModel: "board", ChipModel: "chip", HWRev: "v2"}, FirmwareVersion: "1.0.0"}
	r := Release{Hardware: q.Hardware, Version: "1.2.0-beta.2", PublishStatus: "published"}
	generic := r
	generic.HWRev = ""
	generic.Version = "9.0.0"
	canary := r
	canary.PublishStatus = "canary"
	canary.Allowlist = []string{"allowed"}
	canary.Version = "1.1.0"
	newer := r
	newer.Version = "1.2.0-beta.10"
	for _, tc := range []struct{ id, want string }{{"allowed", "1.1.0"}, {"other", "1.2.0-beta.10"}} {
		got := selectRelease(tc.id, q, []Release{generic, r, canary, newer})
		if got == nil || got.Version != tc.want {
			t.Fatalf("%s: got %+v", tc.id, got)
		}
	}
	for _, change := range []func(*Release){func(r *Release) { r.FirmwareFamily = "repo" }, func(r *Release) { r.MinFromVersion = "2.0.0" }, func(r *Release) { r.Version = "0.9.0" }, func(r *Release) { r.PublishStatus = "offline" }, func(r *Release) { r.ChipModel = "other" }} {
		x := r
		change(&x)
		if selectRelease("id", q, []Release{x}) != nil {
			t.Fatalf("ineligible %+v", x)
		}
	}
}

func TestReleaseRequiresValidArtifact(t *testing.T) {
	r := Release{Hardware: Hardware{BoardModel: " BOARD ", ChipModel: " Chip ", FirmwareFamily: " Team/repo "}, Version: "1.0.0", Size: 10, DownloadURL: "https://cdn.example.test/a", SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	if err := r.Validate(); err != nil || r.BoardModel != "board" || r.ChipModel != "chip" || r.FirmwareFamily != "Team/repo" {
		t.Fatalf("%+v %v", r, err)
	}
	for _, url := range []string{"http://cdn.test/a", "https://user@cdn.test/a", "/a", "https://cdn.test/a b", "https://"} {
		bad := r
		bad.DownloadURL = url
		if bad.Validate() == nil {
			t.Errorf("accepted %s", url)
		}
	}
	for _, v := range []string{"1.0", "v1.0.0", "01.2.3", "1.2.3-beta.01"} {
		bad := r
		bad.Version = v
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
	r := Release{Hardware: q.Hardware, Version: "1.0.0-100000000000000000000", PublishStatus: "published"}
	if got := selectRelease("id", q, []Release{r}); got == nil {
		t.Fatal("larger numeric prerelease was not selected")
	}
	q.FirmwareVersion, r.Version = r.Version, q.FirmwareVersion
	if got := selectRelease("id", q, []Release{r}); got != nil {
		t.Fatal("downgrade to smaller numeric prerelease was offered")
	}
	r.Version = "1.18446744073709551616.0"
	if got := selectRelease("id", q, []Release{r}); got == nil {
		t.Fatal("valid minor number above uint64 limit was ignored")
	}
}

func TestFirmwareURLRejectsUnicodeControl(t *testing.T) {
	if HTTPS("https://cdn.example.test/firm\u0080ware") {
		t.Fatal("accepted a control character in the download URL")
	}
}
