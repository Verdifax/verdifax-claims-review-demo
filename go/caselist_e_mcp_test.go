package main

// Case list E (group e_mcp), MCP connector: Integration pages.
//
// E-int-33: the claims review demo page says the program decides the verdict
// from the rule answers (pass only when every rule passed), that the model
// only explains it, and that a missing, extra or reordered step breaks the
// job. This test reads the genuine sealed jobs the website serves for
// download (verdifax-website/public/demo/files-attested) and checks:
//   - the verdict and failed rules in each job are decided again from the
//     sealed rule payloads, and the verdict payload is the one the record seals;
//   - the verdict record's sealed job link names every rule step's record, each
//     rule names the claims step and claims names the intake step, so a
//     missing step is shown by name: removing any step leaves a sealed link
//     with no record, and the one deleted step in the owner-control job is
//     shown by its tombstone.

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

type caseE33Step struct {
	Hash     string   // manifest_hash, or a tombstone's record_hash
	Previous []string // the sealed job link's previous_record_hashes
	Deleted  bool
	Content  string // payload.content_hash
}

type caseE33Job struct {
	Name     string
	Steps    map[string]caseE33Step
	Payloads map[string][]byte
	Job      struct {
		Verdict     string           `json:"verdict"`
		FailedRules []string         `json:"failed_rules"`
		RunIDs      map[string]int64 `json:"run_ids"`
	}
}

func caseE33LoadJobs(t *testing.T) []caseE33Job {
	t.Helper()
	dir := filepath.Join(repo, "..", "verdifax-website", "public", "demo", "files-attested")
	zips, _ := filepath.Glob(filepath.Join(dir, "claims-review-*Z.zip"))
	if len(zips) == 0 {
		t.Skipf("the website's genuine demo jobs are not beside this repository (%s)", dir)
	}
	var jobs []caseE33Job
	for _, z := range zips {
		r, err := zip.OpenReader(z)
		if err != nil {
			t.Fatal(err)
		}
		j := caseE33Job{Name: filepath.Base(z), Steps: map[string]caseE33Step{}, Payloads: map[string][]byte{}}
		for _, f := range r.File {
			parts := strings.Split(f.Name, "/")
			if len(parts) < 2 {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(rc)
			rc.Close()
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case len(parts) == 2 && parts[1] == "job.json":
				if err := json.Unmarshal(data, &j.Job); err != nil {
					t.Fatal(err)
				}
			case len(parts) == 3 && parts[1] == "payloads" && strings.HasSuffix(parts[2], ".json"):
				j.Payloads[strings.TrimSuffix(parts[2], ".json")] = data
			case len(parts) == 3 && parts[1] == "steps" && strings.HasSuffix(parts[2], ".json"):
				var rec struct {
					ManifestHash string `json:"manifest_hash"`
					RecordHash   string `json:"record_hash"`
					StepID       string `json:"step_id"`
					Payload      struct {
						ContentHash string `json:"content_hash"`
					} `json:"payload"`
					Nrep struct {
						Job struct {
							StepID   string   `json:"step_id"`
							Previous []string `json:"previous_record_hashes"`
						} `json:"job"`
					} `json:"nrep"`
				}
				if err := json.Unmarshal(data, &rec); err != nil {
					t.Fatal(err)
				}
				if strings.HasSuffix(parts[2], ".deleted.json") {
					j.Steps[rec.StepID] = caseE33Step{Hash: rec.RecordHash, Deleted: true}
				} else {
					j.Steps[rec.Nrep.Job.StepID] = caseE33Step{Hash: rec.ManifestHash, Previous: rec.Nrep.Job.Previous,
						Content: rec.Payload.ContentHash}
				}
			}
		}
		r.Close()
		jobs = append(jobs, j)
	}
	return jobs
}

// caseE33Missing names each sealed link whose record is not among the steps
// given, by the step the link belongs to.
func caseE33Missing(steps map[string]caseE33Step) []string {
	have := map[string]bool{}
	for _, s := range steps {
		have[s.Hash] = true
	}
	var missing []string
	for name, s := range steps {
		for _, h := range s.Previous {
			if !have[h] {
				missing = append(missing, name+"<-"+h)
			}
		}
	}
	sort.Strings(missing)
	return missing
}

func TestCaseE_Int33_ClaimsReviewDemoVerdictAndMissingSteps(t *testing.T) {
	jobs := caseE33LoadJobs(t)
	withVerdict, withDeleted := 0, 0
	for _, j := range jobs {
		verdictBytes, ok := j.Payloads["verdict"]
		if !ok {
			continue
		}
		withVerdict++
		var vp struct {
			Verdict     string   `json:"verdict"`
			FailedRules []string `json:"failed_rules"`
			Results     []struct {
				RuleID  string `json:"rule_id"`
				Verdict string `json:"verdict"`
				Reason  string `json:"reason"`
			} `json:"results"`
		}
		if err := json.Unmarshal(verdictBytes, &vp); err != nil {
			t.Fatalf("%s: %v", j.Name, err)
		}
		// The verdict payload beside the record is the one the record seals.
		sum := sha256.Sum256(verdictBytes)
		if got := hex.EncodeToString(sum[:]); got != j.Steps["verdict"].Content {
			t.Errorf("%s: payloads/verdict.json hashes to %s, the record seals %s", j.Name, got, j.Steps["verdict"].Content)
		}
		// Decide the verdict again from the sealed rule payloads.
		var ruleIDs []string
		for name := range j.Payloads {
			if strings.HasPrefix(name, "rule-") {
				ruleIDs = append(ruleIDs, name)
			}
		}
		sort.Strings(ruleIDs)
		if len(ruleIDs) != 15 {
			t.Errorf("%s: %d rule payloads, want 15", j.Name, len(ruleIDs))
		}
		failed := []string{}
		for i, id := range ruleIDs {
			var rp struct {
				RuleID  string `json:"rule_id"`
				Verdict string `json:"verdict"`
				Reason  string `json:"reason"`
			}
			if err := json.Unmarshal(j.Payloads[id], &rp); err != nil {
				t.Fatalf("%s %s: %v", j.Name, id, err)
			}
			if rp.Verdict != "pass" {
				failed = append(failed, id)
			}
			if i < len(vp.Results) && (vp.Results[i].RuleID != id || vp.Results[i].Verdict != rp.Verdict || vp.Results[i].Reason != rp.Reason) {
				t.Errorf("%s: the verdict's result %d does not repeat the sealed %s answer", j.Name, i, id)
			}
		}
		want := "pass"
		if len(failed) > 0 {
			want = "fail"
		}
		if vp.Verdict != want || !reflect.DeepEqual(vp.FailedRules, failed) {
			t.Errorf("%s: sealed verdict %q failed %v; decided again from the rules: %q failed %v", j.Name, vp.Verdict, vp.FailedRules, want, failed)
		}
		if j.Job.Verdict != want || !reflect.DeepEqual(append([]string{}, j.Job.FailedRules...), failed) {
			t.Errorf("%s: job.json shows %q failed %v, want %q failed %v", j.Name, j.Job.Verdict, j.Job.FailedRules, want, failed)
		}
		// The sealed links bind every step: verdict after the 15 rules, each
		// rule after claims, claims after intake.
		var ruleHashes []string
		for _, id := range ruleIDs {
			ruleHashes = append(ruleHashes, j.Steps[id].Hash)
		}
		sort.Strings(ruleHashes)
		gotPrev := append([]string{}, j.Steps["verdict"].Previous...)
		sort.Strings(gotPrev)
		if !reflect.DeepEqual(gotPrev, ruleHashes) {
			t.Errorf("%s: the verdict's sealed link does not name exactly the 15 rule records", j.Name)
		}
		for _, id := range ruleIDs {
			if s := j.Steps[id]; !s.Deleted && !reflect.DeepEqual(s.Previous, []string{j.Steps["claims"].Hash}) {
				t.Errorf("%s: %s is not linked after claims", j.Name, id)
			}
		}
		if !reflect.DeepEqual(j.Steps["claims"].Previous, []string{j.Steps["intake"].Hash}) {
			t.Errorf("%s: claims is not linked after intake", j.Name)
		}
		// Every step is present: no link is left without a record.
		if m := caseE33Missing(j.Steps); len(m) != 0 {
			t.Errorf("%s: links with no record: %v", j.Name, m)
		}
		// A deleted step is shown by its tombstone; without it the link that
		// names it is shown as missing, by the step that names it.
		for name, s := range j.Steps {
			if !s.Deleted {
				continue
			}
			withDeleted++
			rest := map[string]caseE33Step{}
			for k, v := range j.Steps {
				if k != name {
					rest[k] = v
				}
			}
			if m := caseE33Missing(rest); !reflect.DeepEqual(m, []string{"verdict<-" + s.Hash}) {
				t.Errorf("%s: without the tombstone of %s, the missing links read %v", j.Name, name, m)
			}
		}
		// Removing any one rule step leaves exactly its link in the verdict
		// unmatched, so a missing step is always shown.
		for _, id := range ruleIDs {
			rest := map[string]caseE33Step{}
			for k, v := range j.Steps {
				if k != id {
					rest[k] = v
				}
			}
			if m := caseE33Missing(rest); !reflect.DeepEqual(m, []string{"verdict<-" + j.Steps[id].Hash}) {
				t.Errorf("%s: removing %s shows %v", j.Name, id, m)
			}
		}
	}
	if withVerdict == 0 {
		t.Fatal("no genuine job with a verdict was read")
	}
	if withDeleted == 0 {
		t.Error("no genuine job with a deleted step was read")
	}
}
