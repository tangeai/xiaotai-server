package mysql

import (
	"errors"
	"testing"

	r "thing-connect/internal/recognition"
)

func TestSharedRecognitionSelection(t *testing.T) {
	private := r.Scheme{ID: "private", Version: 2, OwnerOnly: true, Pipeline: r.PipelineAudioDirect}
	sound := r.Scheme{ID: "sound", Version: 1, Pipeline: r.PipelineAudioDirect}
	meeting := r.Scheme{ID: "meeting", Version: 1, Pipeline: r.PipelineAudioASRLLM, OwnerOnly: true}
	image := r.Scheme{ID: "image", Version: 1, Pipeline: r.PipelineImageBatchLLM, OwnerOnly: true}
	shared := []r.Scheme{sound, meeting, image}

	on, bindings, err := guestSelection(true, shared, shared, true, []r.Scheme{private, meeting})
	if err != nil || !on || len(bindings) != 4 || bindings[0].ID != "sound" || bindings[1].ID != "meeting" || bindings[2].ID != "image" || bindings[3].ID != "private" {
		t.Fatalf("shared selection should preserve the private sound type once: %v %v %v", on, bindings, err)
	}
	on, bindings, err = guestSelection(false, nil, nil, true, []r.Scheme{meeting, image, private})
	if err != nil || !on || len(bindings) != 1 || bindings[0].ID != "private" {
		t.Fatalf("removing guest selection muted a hidden sound type: %v %v %v", on, bindings, err)
	}
	on, bindings, err = guestSelection(false, nil, nil, true, shared)
	if err != nil || on || len(bindings) != 0 {
		t.Fatalf("failed to disable last shared scheme: %v %v %v", on, bindings, err)
	}
	if _, _, err = guestSelection(true, shared, shared, false, []r.Scheme{private}); !errors.Is(err, r.ErrForbidden) {
		t.Fatalf("guest enabled disabled private type: %v", err)
	}
	prior := private
	prior.Version = 1
	prior.OwnerOnly = false
	for _, pair := range [][2]r.Scheme{{prior, private}, {private, prior}, {private, private}} {
		if _, _, err = guestSelection(true, []r.Scheme{pair[0]}, []r.Scheme{pair[1]}, true, nil); !errors.Is(err, r.ErrForbidden) {
			t.Fatalf("guest chose private type: %v", err)
		}
	}
	full := make([]r.Scheme, r.MaxTypes)
	if _, _, err = guestSelection(true, full, full, true, []r.Scheme{private}); !errors.Is(err, r.ErrInvalid) {
		t.Fatalf("selection exceeds limit: %v", err)
	}
}
