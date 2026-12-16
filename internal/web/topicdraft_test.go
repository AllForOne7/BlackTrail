package web

import (
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/editor"
)

func TestTopicHidden(t *testing.T) {
	topics := []editor.Topic{{ID: 1, Status: editor.Published}, {ID: 2, Status: editor.Draft}}
	for id, want := range map[int64]bool{1: false, 2: true, 3: false, 0: false} {
		if got := topicHidden(topics, id); got != want {
			t.Errorf("topic %d: hidden %v, want %v", id, got, want)
		}
	}
}
