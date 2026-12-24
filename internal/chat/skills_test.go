package chatservice

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/firebase/genkit/go/ai"
)

func TestEmbeddedSkillsAreValid(t *testing.T) {
	skills, errs := parseSkillsFS(embeddedSkills)
	if len(errs) > 0 {
		t.Fatalf("embedded skills failed to load: %v", errs)
	}
	if len(skills) == 0 {
		t.Fatal("expected at least one embedded skill")
	}
	var calendar, guide, adminSkill *skillDefinition
	names := make([]string, 0, len(skills))
	for i := range skills {
		skill := &skills[i]
		names = append(names, skill.Name)
		switch skill.Name {
		case "calendar":
			calendar = skill
		case "folio-guide":
			guide = skill
		case "folio-admin":
			adminSkill = skill
		}
	}
	if calendar == nil {
		t.Fatalf("calendar skill not found in %v", names)
	}
	if strings.TrimSpace(calendar.Description) == "" {
		t.Fatal("calendar skill has empty description")
	}
	if strings.TrimSpace(calendar.Body) == "" {
		t.Fatal("calendar skill has empty instructions")
	}
	if lines := len(strings.Split(calendar.Body, "\n")); lines >= 500 {
		t.Fatalf("calendar SKILL.md body has %d lines, want under 500", lines)
	}
	for _, needle := range []string{
		"confirmation card",
		"do not ask the user to confirm",
		"recurrence_id",
		"timezone",
		"find_free_time",
	} {
		if !strings.Contains(strings.ToLower(calendar.Body), strings.ToLower(needle)) {
			t.Fatalf("calendar skill missing %q", needle)
		}
	}
	if guide == nil {
		t.Fatalf("folio-guide skill not found in %v", names)
	}
	if guide.AdminOnly {
		t.Fatal("folio-guide should be available to all users")
	}
	if lines := len(strings.Split(guide.Body, "\n")); lines >= 500 {
		t.Fatalf("folio-guide SKILL.md body has %d lines, want under 500", lines)
	}
	for _, needle := range []string{
		"WebDAV",
		"CalDAV",
		"Settings → Notifications",
		"references/devices-webdav-caldav.md",
	} {
		if !strings.Contains(guide.Body, needle) {
			t.Fatalf("folio-guide skill missing %q", needle)
		}
	}
	if adminSkill == nil {
		t.Fatalf("folio-admin skill not found in %v", names)
	}
	if !adminSkill.AdminOnly {
		t.Fatal("folio-admin must be admin only")
	}
	if lines := len(strings.Split(adminSkill.Body, "\n")); lines >= 500 {
		t.Fatalf("folio-admin SKILL.md body has %d lines, want under 500", lines)
	}
	for _, needle := range []string{
		"Admin panel",
		"Members",
		"storage",
		"AI",
		"security",
		"references/deployment-config.md",
	} {
		if !strings.Contains(strings.ToLower(adminSkill.Body), strings.ToLower(needle)) {
			t.Fatalf("folio-admin skill missing %q", needle)
		}
	}
}

func TestParseSkillFrontmatter(t *testing.T) {
	valid := []byte("---\nname: demo\ndescription: >\n  A demo skill that explains\n  how and when to use it.\nallowed-tools: [list_calendars]\nunknown-field: ignored\n---\n\n# Demo\n\nDo the thing.\n")
	name, description, body, adminOnly, err := parseSkillMarkdown(valid)
	if err != nil {
		t.Fatalf("parseSkillMarkdown(valid) error = %v", err)
	}
	if adminOnly {
		t.Fatal("parseSkillMarkdown(valid) adminOnly = true, want false")
	}
	if name != "demo" {
		t.Fatalf("name = %q, want demo", name)
	}
	if description != "A demo skill that explains how and when to use it." {
		t.Fatalf("description = %q", description)
	}
	if body != "# Demo\n\nDo the thing." {
		t.Fatalf("body = %q", body)
	}
	admin, _, _, isAdmin, err := parseSkillMarkdown([]byte("---\nname: admin\ndescription: Admin skill\naudience: admin\n---\n\nBody"))
	if err != nil || !isAdmin || admin != "admin" {
		t.Fatalf("parseSkillMarkdown(admin) = %q, admin=%v, err=%v", admin, isAdmin, err)
	}

	cases := map[string]string{
		"missing frontmatter":  "no frontmatter here",
		"unclosed frontmatter": "---\nname: demo\ndescription: x\n",
		"missing name":         "---\ndescription: something useful\n---\n\nBody",
		"bad name":             "---\nname: Demo_Skill\ndescription: something useful\n---\n\nBody",
		"leading hyphen":       "---\nname: -demo\ndescription: something useful\n---\n\nBody",
		"missing description":  "---\nname: demo\n---\n\nBody",
		"bad audience":         "---\nname: demo\ndescription: something useful\naudience: staff\n---\n\nBody",
		"empty body":           "---\nname: demo\ndescription: something useful\n---\n\n   \n",
		"long description":     "---\nname: demo\ndescription: " + strings.Repeat("a", 1025) + "\n---\n\nBody",
	}
	for label, input := range cases {
		if _, _, _, _, err := parseSkillMarkdown([]byte(input)); err == nil {
			t.Fatalf("parseSkillMarkdown(%s) expected error", label)
		}
	}
}

func TestParseSkillsFSValidationAndFiles(t *testing.T) {
	fsys := fstest.MapFS{
		"skills/demo/SKILL.md":              &fstest.MapFile{Data: []byte("---\nname: demo\ndescription: Demo skill\n---\n\nInstructions")},
		"skills/demo/references/guide.md":   &fstest.MapFile{Data: []byte("Guide")},
		"skills/demo/examples.md":           &fstest.MapFile{Data: []byte("Examples")},
		"skills/broken-name/SKILL.md":       &fstest.MapFile{Data: []byte("---\nname: other\ndescription: Broken skill\n---\n\nBody")},
		"skills/too-deep/SKILL.md":          &fstest.MapFile{Data: []byte("---\nname: too-deep\ndescription: Too deep\n---\n\nBody")},
		"skills/too-deep/references/a/b.md": &fstest.MapFile{Data: []byte("Nested")},
	}
	skills, errs := parseSkillsFS(fsys)
	if len(skills) != 1 || skills[0].Name != "demo" {
		t.Fatalf("loaded skills = %+v", skills)
	}
	if len(errs) != 2 {
		t.Fatalf("errors = %v, want 2", errs)
	}
	wantFiles := []string{"examples.md", "references/guide.md"}
	if strings.Join(skills[0].FileList, ",") != strings.Join(wantFiles, ",") {
		t.Fatalf("file list = %v, want %v", skills[0].FileList, wantFiles)
	}
	if string(skills[0].Files["references/guide.md"]) != "Guide" {
		t.Fatalf("supporting file contents not loaded: %q", skills[0].Files["references/guide.md"])
	}
}

func TestLoadSkillTools(t *testing.T) {
	svc := &Service{skills: []skillDefinition{
		{
			Name:        "demo",
			Description: "Demo skill",
			Body:        "# Demo\n\nFollow these steps.",
			Files:       map[string][]byte{"references/guide.md": []byte("Guide content")},
			FileList:    []string{"references/guide.md"},
		},
		{
			Name:        "admin-only",
			Description: "Admin skill",
			Body:        "Admin instructions",
			AdminOnly:   true,
		},
	}}
	ctx := &ai.ToolContext{Context: context.Background()}

	loaded, err := svc.toolLoadSkill(ctx, loadSkillInput{Name: "demo"})
	if err != nil {
		t.Fatalf("toolLoadSkill() error = %v", err)
	}
	if loaded["instructions"] != "# Demo\n\nFollow these steps." {
		t.Fatalf("instructions = %v", loaded["instructions"])
	}
	files, _ := loaded["files"].([]string)
	if len(files) != 1 || files[0] != "references/guide.md" {
		t.Fatalf("files = %v", loaded["files"])
	}
	if _, err := svc.toolLoadSkill(ctx, loadSkillInput{Name: "missing"}); err == nil || !strings.Contains(err.Error(), "unknown skill") {
		t.Fatalf("unknown skill error = %v", err)
	}

	file, err := svc.toolLoadSkillFile(ctx, loadSkillFileInput{Skill: "demo", Path: "references/guide.md"})
	if err != nil {
		t.Fatalf("toolLoadSkillFile() error = %v", err)
	}
	if file["content"] != "Guide content" {
		t.Fatalf("content = %v", file["content"])
	}
	for _, badPath := range []string{"", "SKILL.md", "../secret", "references/../guide.md", "/etc/passwd", "references/a/b.md"} {
		if _, err := svc.toolLoadSkillFile(ctx, loadSkillFileInput{Skill: "demo", Path: badPath}); err == nil {
			t.Fatalf("toolLoadSkillFile(%q) expected error", badPath)
		}
	}
	if _, err := svc.toolLoadSkillFile(ctx, loadSkillFileInput{Skill: "demo", Path: "references/missing.md"}); err == nil {
		t.Fatal("missing skill file expected error")
	}
	if _, err := svc.toolLoadSkill(ctx, loadSkillInput{Name: "admin-only"}); err == nil {
		t.Fatal("admin skill should not be loadable by a regular user")
	}
	adminCtx := &ai.ToolContext{Context: withRequestState(context.Background(), &requestState{userID: 1, systemAdmin: true})}
	loadedAdmin, err := svc.toolLoadSkill(adminCtx, loadSkillInput{Name: "admin-only"})
	if err != nil || loadedAdmin["instructions"] != "Admin instructions" {
		t.Fatalf("admin toolLoadSkill() = %v, %v", loadedAdmin, err)
	}
}

func TestSystemPromptFiltersAdminSkills(t *testing.T) {
	svc := &Service{skills: []skillDefinition{
		{Name: "folio-guide", Description: "User guide", Body: "User guide body"},
		{Name: "folio-admin", Description: "Admin guide", Body: "Admin guide body", AdminOnly: true},
	}}
	regular := svc.systemPrompt(&PreparedChat{}, "")
	if !strings.Contains(regular, "- folio-guide: User guide") {
		t.Fatalf("regular prompt missing user guide:\n%s", regular)
	}
	if strings.Contains(regular, "folio-admin") || strings.Contains(regular, "Admin guide") {
		t.Fatalf("regular prompt must hide admin skill:\n%s", regular)
	}
	admin := svc.systemPrompt(&PreparedChat{systemAdmin: true}, "")
	if !strings.Contains(admin, "- folio-admin: Admin guide") {
		t.Fatalf("admin prompt missing admin skill:\n%s", admin)
	}
	if strings.Contains(admin, "Admin guide body") {
		t.Fatalf("system prompt should not include skill bodies:\n%s", admin)
	}
}

func TestSystemPromptIncludesSkillMetadataAndTimezone(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{skills: []skillDefinition{{
		Name:        "calendar",
		Description: "Manage calendars and events",
		Body:        "SECRET SKILL BODY SHOULD NOT BE IN PROMPT",
	}}}
	prompt := svc.systemPrompt(&PreparedChat{timezone: "Europe/Berlin", loc: loc}, "")
	for _, needle := range []string{
		"# Skills",
		"- calendar: Manage calendars and events",
		"load_skill",
		"User timezone: Europe/Berlin",
		"Current date and time:",
	} {
		if !strings.Contains(prompt, needle) {
			t.Fatalf("system prompt missing %q:\n%s", needle, prompt)
		}
	}
	if strings.Contains(prompt, "SECRET SKILL BODY") {
		t.Fatalf("system prompt should list metadata only:\n%s", prompt)
	}
	noSkills := (&Service{}).systemPrompt(&PreparedChat{}, "")
	if strings.Contains(noSkills, "# Skills") {
		t.Fatalf("prompt without skills should omit Skills section:\n%s", noSkills)
	}
	if !strings.Contains(noSkills, "User timezone: UTC") {
		t.Fatalf("prompt should fall back to UTC:\n%s", noSkills)
	}
}
