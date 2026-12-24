package chatservice

import "testing"

func TestRewriteAnswerPathLinks(t *testing.T) {
	const fileID = 2134838596144730112
	const path = "My files / glock_side.png"
	answer := "The image with a gun, named [glock_side.png](folio://file/2134838596144730112), is located in the root directory: My files / glock_side.png."
	got := rewriteAnswerPathLinks(answer, []pathLinkTarget{{ID: fileID, Path: path}})
	want := "The image with a gun, named [glock_side.png](folio://file/2134838596144730112), is located in the root directory: [My files / glock_side.png](folio://breadcrumb/2134838596144730112)."
	if got != want {
		t.Fatalf("rewriteAnswerPathLinks() = %q, want %q", got, want)
	}

	noSpaces := "Путь к файлу: My files/glock_side.png"
	got = rewriteAnswerPathLinks(noSpaces, []pathLinkTarget{{ID: fileID, Path: path}})
	want = "Путь к файлу: [My files / glock_side.png](folio://breadcrumb/2134838596144730112)"
	if got != want {
		t.Fatalf("rewriteAnswerPathLinks(noSpaces) = %q, want %q", got, want)
	}

	wrongLink := "File is at [My files / glock_side.png](folio://file/2134838596144730112)."
	got = rewriteAnswerPathLinks(wrongLink, []pathLinkTarget{{ID: fileID, Path: path}})
	want = "File is at [My files / glock_side.png](folio://breadcrumb/2134838596144730112)."
	if got != want {
		t.Fatalf("rewriteAnswerPathLinks(wrongLink) = %q, want %q", got, want)
	}

	alreadyLinked := "File is at [My files / glock_side.png](folio://breadcrumb/2134838596144730112)."
	if got := rewriteAnswerPathLinks(alreadyLinked, []pathLinkTarget{{ID: fileID, Path: path}}); got != alreadyLinked {
		t.Fatalf("rewriteAnswerPathLinks(alreadyLinked) = %q, want unchanged", got)
	}
}

func TestRewriteAnswerPathLinksSkipsCodeAndPrefixes(t *testing.T) {
	const fileID = int64(42)
	targets := []pathLinkTarget{
		{ID: 1, Path: "My files / Work"},
		{ID: fileID, Path: "My files / Work / report.pdf"},
	}
	answer := "Use `My files / Work / report.pdf` or the file at My files / Work / report.pdf; don't touch My files / Work / report.pdf.bak or [My files / Work / report.pdf](folio://file/42)."
	got := rewriteAnswerPathLinks(answer, targets)
	want := "Use `My files / Work / report.pdf` or the file at [My files / Work / report.pdf](folio://breadcrumb/42); don't touch My files / Work / report.pdf.bak or [My files / Work / report.pdf](folio://breadcrumb/42)."
	if got != want {
		t.Fatalf("rewriteAnswerPathLinks() = %q, want %q", got, want)
	}
}

func TestRewriteAnswerPathLinksKeepsCalendarEventLinks(t *testing.T) {
	targets := []pathLinkTarget{{ID: 42, Path: "My files / Work / report.pdf"}}
	answer := "Meeting: [My files / Work / report.pdf](folio://event/99), file: [My files / Work / report.pdf](folio://file/42)."
	got := rewriteAnswerPathLinks(answer, targets)
	want := "Meeting: [My files / Work / report.pdf](folio://event/99), file: [My files / Work / report.pdf](folio://breadcrumb/42)."
	if got != want {
		t.Fatalf("rewriteAnswerPathLinks() = %q, want %q", got, want)
	}
}

func TestRewriteAnswerPathLinksIgnoresFolderPrefixMatch(t *testing.T) {
	targets := []pathLinkTarget{{ID: 7, Path: "My files / Work"}}
	answer := "See My files / Work / notes.txt"
	if got := rewriteAnswerPathLinks(answer, targets); got != answer {
		t.Fatalf("folder prefix should not be rewritten: %q", got)
	}
}
