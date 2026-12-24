package chatservice

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/firebase/genkit/go/ai"
	"gopkg.in/yaml.v3"
)

//go:embed all:skills
var embeddedSkills embed.FS

type skillDefinition struct {
	Name        string
	Description string
	Body        string
	Files       map[string][]byte
	FileList    []string
	AdminOnly   bool
}

type loadSkillInput struct {
	Name string `json:"name" jsonschema_description:"The exact skill name shown in the Skills section of the system prompt."`
}

type loadSkillFileInput struct {
	Skill string `json:"skill" jsonschema_description:"The exact skill name that owns the file."`
	Path  string `json:"path" jsonschema_description:"Relative path to the supporting file inside the skill directory, such as references/examples.md."`
}

var skillNamePattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func loadEmbeddedSkills() []skillDefinition {
	skills, errs := parseSkillsFS(embeddedSkills)
	for _, err := range errs {
		slog.Warn("unable to load chat skill", slog.String("error", err.Error()))
	}
	return skills
}

func parseSkillsFS(fsys fs.FS) ([]skillDefinition, []error) {
	entries, err := fs.ReadDir(fsys, "skills")
	if err != nil {
		return nil, []error{fmt.Errorf("read skills directory: %w", err)}
	}
	var dirs []string
	for _, entry := range entries {
		if entry.IsDir() {
			dirs = append(dirs, entry.Name())
		}
	}
	sort.Strings(dirs)
	skills := make([]skillDefinition, 0, len(dirs))
	var errs []error
	seen := map[string]string{}
	for _, dir := range dirs {
		skill, err := parseSkillDir(fsys, dir)
		if err != nil {
			errs = append(errs, fmt.Errorf("skill %q: %w", dir, err))
			continue
		}
		if previous, ok := seen[skill.Name]; ok {
			errs = append(errs, fmt.Errorf("skill %q: duplicate skill name %q (already defined in %q)", dir, skill.Name, previous))
			continue
		}
		seen[skill.Name] = dir
		skills = append(skills, skill)
	}
	return skills, errs
}

func parseSkillDir(fsys fs.FS, dir string) (skillDefinition, error) {
	sub, err := fs.Sub(fsys, path.Join("skills", dir))
	if err != nil {
		return skillDefinition{}, err
	}
	raw, err := fs.ReadFile(sub, "SKILL.md")
	if err != nil {
		return skillDefinition{}, fmt.Errorf("missing SKILL.md: %w", err)
	}
	name, description, body, adminOnly, err := parseSkillMarkdown(raw)
	if err != nil {
		return skillDefinition{}, err
	}
	if name != dir {
		return skillDefinition{}, fmt.Errorf("name %q must match directory name %q", name, dir)
	}
	files := map[string][]byte{}
	var fileList []string
	err = fs.WalkDir(sub, ".", func(filePath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel := path.Clean(strings.TrimPrefix(filePath, "./"))
		if rel == "SKILL.md" {
			return nil
		}
		if strings.Count(rel, "/") > 1 {
			return fmt.Errorf("supporting file %q must be at most one directory deep", rel)
		}
		data, readErr := fs.ReadFile(sub, filePath)
		if readErr != nil {
			return readErr
		}
		files[rel] = data
		fileList = append(fileList, rel)
		return nil
	})
	if err != nil {
		return skillDefinition{}, err
	}
	sort.Strings(fileList)
	return skillDefinition{
		Name:        name,
		Description: description,
		Body:        body,
		Files:       files,
		FileList:    fileList,
		AdminOnly:   adminOnly,
	}, nil
}

func parseSkillMarkdown(raw []byte) (string, string, string, bool, error) {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" {
		return "", "", "", false, errors.New("SKILL.md must start with YAML frontmatter")
	}
	closeIndex := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			closeIndex = i
			break
		}
	}
	if closeIndex < 0 {
		return "", "", "", false, errors.New("missing closing frontmatter delimiter")
	}
	var frontmatter struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
		Audience    string `yaml:"audience"`
	}
	if err := yaml.Unmarshal([]byte(strings.Join(lines[1:closeIndex], "\n")), &frontmatter); err != nil {
		return "", "", "", false, fmt.Errorf("invalid YAML frontmatter: %w", err)
	}
	name := strings.TrimSpace(frontmatter.Name)
	description := strings.Join(strings.Fields(strings.TrimSpace(frontmatter.Description)), " ")
	audience := strings.ToLower(strings.TrimSpace(frontmatter.Audience))
	if audience != "" && audience != "user" && audience != "admin" {
		return "", "", "", false, fmt.Errorf("invalid audience %q: use user or admin", frontmatter.Audience)
	}
	body := strings.TrimSpace(strings.Join(lines[closeIndex+1:], "\n"))
	if name == "" || len(name) > 64 || !skillNamePattern.MatchString(name) {
		return "", "", "", false, fmt.Errorf("invalid skill name %q: use lowercase letters, digits, and single hyphens (max 64 chars)", name)
	}
	if description == "" {
		return "", "", "", false, errors.New("skill description is required")
	}
	if utf8.RuneCountInString(description) > 1024 {
		return "", "", "", false, errors.New("skill description must be at most 1024 characters")
	}
	if body == "" {
		return "", "", "", false, errors.New("skill instructions are empty")
	}
	return name, description, body, audience == "admin", nil
}

func (s *Service) skillByName(name string, admin bool) (skillDefinition, bool) {
	name = strings.TrimSpace(name)
	for _, skill := range s.skills {
		if skill.Name == name {
			if skill.AdminOnly && !admin {
				return skillDefinition{}, false
			}
			return skill, true
		}
	}
	return skillDefinition{}, false
}

func (s *Service) visibleSkills(admin bool) []skillDefinition {
	out := make([]skillDefinition, 0, len(s.skills))
	for _, skill := range s.skills {
		if skill.AdminOnly && !admin {
			continue
		}
		out = append(out, skill)
	}
	return out
}

func visibleSkillNames(skills []skillDefinition) []string {
	names := make([]string, 0, len(skills))
	for _, skill := range skills {
		names = append(names, skill.Name)
	}
	return names
}

func toolAdminAccess(ctx *ai.ToolContext) bool {
	state := stateFromContext(ctx)
	return state != nil && state.systemAdmin
}

func (s *Service) toolLoadSkill(ctx *ai.ToolContext, input loadSkillInput) (map[string]any, error) {
	admin := toolAdminAccess(ctx)
	skill, ok := s.skillByName(input.Name, admin)
	if !ok {
		available := visibleSkillNames(s.visibleSkills(admin))
		if len(available) == 0 {
			return nil, failTool(ctx, "no skills are available")
		}
		return nil, failTool(ctx, "unknown skill: use one of "+strings.Join(available, ", "))
	}
	files := append([]string{}, skill.FileList...)
	return map[string]any{
		"name":         skill.Name,
		"description":  skill.Description,
		"instructions": skill.Body,
		"files":        files,
		"result_note":  fmt.Sprintf("Skill %q was loaded in this turn. Call load_skill again if you need its instructions in a later turn.", skill.Name),
	}, nil
}

func (s *Service) toolLoadSkillFile(ctx *ai.ToolContext, input loadSkillFileInput) (map[string]any, error) {
	admin := toolAdminAccess(ctx)
	skill, ok := s.skillByName(input.Skill, admin)
	if !ok {
		return nil, failTool(ctx, "unknown skill")
	}
	rawPath := strings.TrimSpace(strings.ReplaceAll(input.Path, "\\", "/"))
	if rawPath == "" {
		return nil, failTool(ctx, "path is required")
	}
	for _, part := range strings.Split(rawPath, "/") {
		if part == ".." || part == "." || part == "" {
			return nil, failTool(ctx, "invalid skill file path")
		}
	}
	clean := path.Clean(rawPath)
	if strings.HasPrefix(clean, "/") || clean == "SKILL.md" || strings.Count(clean, "/") > 1 {
		return nil, failTool(ctx, "invalid skill file path; supporting files are at most one directory deep")
	}
	data, ok := skill.Files[clean]
	if !ok {
		available := strings.Join(skill.FileList, ", ")
		if available == "" {
			available = "none"
		}
		return nil, failTool(ctx, "skill file not found; available files: "+available)
	}
	if len(data) > 256*1024 || !utf8.Valid(data) {
		return nil, failTool(ctx, "skill file is not a readable text file")
	}
	return map[string]any{
		"skill":       skill.Name,
		"path":        clean,
		"content":     string(data),
		"result_note": fmt.Sprintf("Skill file %q from skill %q was loaded in this turn. Call load_skill_file again if you need it in a later turn.", clean, skill.Name),
	}, nil
}
