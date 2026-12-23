package chatservice

import (
	"context"
	"strings"
	"testing"

	"github.com/firebase/genkit/go/ai"
)

func TestFindKnownFileIDs(t *testing.T) {
	state := newRequestState(1, nil)
	state.rememberFile(FileSnapshot{ID: 10, Name: "Gemini_Generated_Image_e77c52b2ffac0452.jpeg"})
	state.rememberFile(FileSnapshot{ID: 11, Name: "README.md"})
	state.rememberFile(FileSnapshot{ID: 12, Name: "nested/README.md"})

	for _, raw := range []string{"README.md", "readme.md", "nested\\README.md", "docs/readme.md"} {
		got := state.findKnownFileIDs(raw)
		if len(got) == 0 {
			t.Fatalf("findKnownFileIDs(%q) returned no matches", raw)
		}
	}
	if got := state.findKnownFileIDs("Gemini_Generated_Image_e77c52b2ffac0452"); len(got) != 1 || got[0] != 10 {
		t.Fatalf("findKnownFileIDs(stem) = %v, want [10]", got)
	}
	if got := state.findKnownFileIDs("missing.txt"); len(got) != 0 {
		t.Fatalf("findKnownFileIDs(missing) = %v, want none", got)
	}
}

func TestInjectPendingImages(t *testing.T) {
	state := newRequestState(1, nil)
	state.queueImage(imageAttachment{
		fileID:   7,
		name:     "photo.jpg",
		mimeType: "image/jpeg",
		dataURL:  "data:image/jpeg;base64,aGk=",
	})
	if state.queueImage(imageAttachment{
		fileID:   7,
		name:     "photo.jpg",
		mimeType: "image/jpeg",
		dataURL:  "data:image/jpeg;base64,aGk=",
	}) {
		t.Fatal("duplicate image should not be queued twice")
	}

	request := &ai.ModelRequest{
		Messages: []*ai.Message{
			ai.NewUserTextMessage("previous question"),
			ai.NewModelTextMessage("previous answer"),
			ai.NewUserTextMessage("what is this?"),
		},
	}
	state.injectPendingImages(request)
	if len(request.Messages) != 3 {
		t.Fatalf("messages length = %d, want 3", len(request.Messages))
	}
	last := request.Messages[2]
	var media *ai.Part
	for _, part := range last.Content {
		if part.IsMedia() {
			media = part
		}
	}
	if media == nil {
		t.Fatal("expected injected media part on latest user message")
	}
	if media.ContentType != "image/jpeg" || !strings.HasPrefix(media.Text, "data:image/jpeg;base64,") {
		t.Fatalf("unexpected media part: %+v", media)
	}
	if strings.Contains(request.Messages[0].Text(), "Attached image") {
		t.Fatal("image should only be attached to latest user message")
	}

	// A second injection with no queued images is a no-op.
	before := len(last.Content)
	state.injectPendingImages(request)
	if len(request.Messages[2].Content) != before {
		t.Fatal("inject with empty queue should not change message")
	}
}

func TestReferencedFilesNote(t *testing.T) {
	svc := &Service{}
	state := newRequestState(1, nil)
	note := svc.referencedFilesNote(context.Background(), state, []FileSnapshot{
		{ID: 42, Name: "photo.jpg"},
		{ID: 42, Name: "photo.jpg"},
		{ID: 43, Name: "README.md"},
	})
	if !strings.Contains(note, "photo.jpg (id 42)") || !strings.Contains(note, "README.md (id 43)") {
		t.Fatalf("unexpected referenced files note: %q", note)
	}
	if strings.Count(note, "photo.jpg") != 1 {
		t.Fatalf("duplicate file in note: %q", note)
	}
	if got := svc.referencedFilesNote(context.Background(), state, nil); got != "" {
		t.Fatalf("referencedFilesNote(nil) = %q, want empty", got)
	}
}

func TestIsSupportedVisionMime(t *testing.T) {
	for _, mime := range []string{"image/jpeg", "image/jpg", "image/png; charset=binary", "image/webp", "image/gif"} {
		if !isSupportedVisionMime(mime) {
			t.Fatalf("isSupportedVisionMime(%q) = false, want true", mime)
		}
	}
	for _, mime := range []string{"image/svg+xml", "application/pdf", ""} {
		if isSupportedVisionMime(mime) {
			t.Fatalf("isSupportedVisionMime(%q) = true, want false", mime)
		}
	}
}

func TestInjectPendingAudio(t *testing.T) {
	state := newRequestState(1, nil)
	attachment := audioAttachment{
		fileID:   21,
		name:     "song.mp3",
		mimeType: "audio/wav",
		dataURL:  "data:audio/wav;base64,aGk=",
	}
	if !state.queueAudio(attachment) {
		t.Fatal("expected audio to be queued")
	}
	if state.queueAudio(attachment) {
		t.Fatal("duplicate audio should not be queued twice")
	}
	request := &ai.ModelRequest{Messages: []*ai.Message{ai.NewUserTextMessage("transcribe this song")}}
	state.injectPendingImages(request)
	var audio *ai.Part
	for _, part := range request.Messages[0].Content {
		if part.IsMedia() && strings.HasPrefix(part.ContentType, "audio/") {
			audio = part
		}
	}
	if audio == nil {
		t.Fatal("expected injected audio media part")
	}
	if audio.ContentType != "audio/wav" || !strings.HasPrefix(audio.Text, "data:audio/wav;base64,") {
		t.Fatalf("unexpected audio part: %+v", audio)
	}
	if !state.hasAttachedAudio(21) {
		t.Fatal("audio should be marked attached")
	}
}

func TestIsAudioMime(t *testing.T) {
	for _, mime := range []string{"audio/mpeg", "audio/wav; charset=binary", "AUDIO/ogg"} {
		if !isAudioMime(mime) {
			t.Fatalf("isAudioMime(%q) = false, want true", mime)
		}
	}
	for _, mime := range []string{"video/mp4", "image/png", ""} {
		if isAudioMime(mime) {
			t.Fatalf("isAudioMime(%q) = true, want false", mime)
		}
	}
}
