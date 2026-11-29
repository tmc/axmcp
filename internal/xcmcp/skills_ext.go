package xcmcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// skillsExtension is the MCP Skills extension identifier.
// See https://modelcontextprotocol.io/extensions/skills/overview.
const skillsExtension = "io.modelcontextprotocol/skills"

// skillsTTLMs is how long clients may cache skill listings.
// The skills are embedded in the binary, so they change only on upgrade.
const skillsTTLMs = 60 * 60 * 1000

type embeddedSkill struct {
	Name        string
	File        string // path inside skills/ in skillsFS
	Description string
}

var embeddedSkills = []embeddedSkill{
	{
		Name:        "preview-rules",
		File:        "preview-rules.md",
		Description: "SwiftUI #Preview macro syntax and container wrapping rules",
	},
	{
		Name:        "swift-conventions",
		File:        "swift-conventions.md",
		Description: "Swift coding conventions, concurrency, and testing preferences",
	},
	{
		Name:        "swiftpm-preview-restructure",
		File:        "swiftpm-preview-restructure.md",
		Description: "Restructure a SwiftPM executable target into a library target for SwiftUI Previews",
	},
}

func skillURI(name, file string) string {
	return "skill://" + name + "/" + file
}

// registerSkillResources exposes every embedded skill as a skill://<name>/SKILL.md
// MCP resource and registers a resource template so lazily exported Xcode skills
// and their reference files can also be read via skill://<name>/<path>.
func registerSkillResources(s *mcp.Server) {
	for _, sk := range embeddedSkills {
		sk := sk
		uri := skillURI(sk.Name, "SKILL.md")
		s.AddResource(&mcp.Resource{
			URI:         uri,
			Name:        sk.Name,
			Description: sk.Description,
			MIMEType:    "text/markdown",
		}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			data, err := skillsFS.ReadFile("skills/" + sk.File)
			if err != nil {
				return nil, mcp.ResourceNotFoundError(req.Params.URI)
			}
			return &mcp.ReadResourceResult{
				Contents: []*mcp.ResourceContents{{
					URI:      uri,
					MIMEType: "text/markdown",
					Text:     string(data),
				}},
			}, nil
		})
	}

	s.AddResourceTemplate(&mcp.ResourceTemplate{
		URITemplate: "skill://{name}/{+file}",
		Name:        "xcode-skill-file",
		Description: "Read a skill document or reference file from embedded or exported Xcode skills",
		MIMEType:    "text/markdown",
	}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		rest, ok := strings.CutPrefix(req.Params.URI, "skill://")
		if !ok {
			return nil, mcp.ResourceNotFoundError(req.Params.URI)
		}
		name, file, ok := strings.Cut(rest, "/")
		if !ok || name == "" || file == "" {
			return nil, mcp.ResourceNotFoundError(req.Params.URI)
		}
		skills, err := allSkills(ctx)
		if err != nil {
			return nil, err
		}
		for _, sk := range skills {
			if sk.entry.Frontmatter["name"] != name {
				continue
			}
			if data, ok := sk.files[file]; ok {
				return &mcp.ReadResourceResult{
					Contents: []*mcp.ResourceContents{{
						URI:      req.Params.URI,
						MIMEType: "text/markdown",
						Text:     string(data),
					}},
				}, nil
			}
		}
		return nil, mcp.ResourceNotFoundError(req.Params.URI)
	})
}

type listSkillsInput struct{}

type skillSummary struct {
	Name        string   `json:"name"`
	URI         string   `json:"uri"`
	Description string   `json:"description,omitempty"`
	Files       []string `json:"files,omitempty"`
}

type listSkillsOutput struct {
	Skills []skillSummary `json:"skills"`
}

type getSkillInput struct {
	Name string `json:"name"`
	File string `json:"file,omitempty"`
}

type getSkillOutput struct {
	Name    string `json:"name"`
	URI     string `json:"uri"`
	Content string `json:"content"`
}

// registerSkillTools registers list_skills and get_skill fallback tools so
// MCP clients that do not implement the io.modelcontextprotocol/skills
// extension can still discover and read embedded and exported Xcode skills.
func registerSkillTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_skills",
		Title:       "List Skills",
		Description: "List embedded xcmcp skills and lazily exported Xcode agent skills (fallback for clients without the MCP Skills extension).",
		Annotations: readOnlyTool("List Skills"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ listSkillsInput) (*mcp.CallToolResult, listSkillsOutput, error) {
		skills, err := allSkills(ctx)
		if err != nil {
			return errResult("list skills: " + err.Error()), listSkillsOutput{}, nil
		}
		out := make([]skillSummary, 0, len(skills))
		for _, sk := range skills {
			files := make([]string, 0, len(sk.entry.Resources))
			for _, r := range sk.entry.Resources {
				if _, rel, ok := strings.Cut(strings.TrimPrefix(r.URI, "skill://"), "/"); ok {
					files = append(files, rel)
				}
			}
			out = append(out, skillSummary{
				Name:        sk.entry.Frontmatter["name"],
				URI:         sk.entry.URI,
				Description: sk.entry.Frontmatter["description"],
				Files:       files,
			})
		}
		return &mcp.CallToolResult{}, listSkillsOutput{Skills: out}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_skill",
		Title:       "Get Skill",
		Description: "Read the markdown body of an embedded or exported Xcode skill by name (and optional relative reference file, default SKILL.md).",
		Annotations: readOnlyTool("Get Skill"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, args getSkillInput) (*mcp.CallToolResult, getSkillOutput, error) {
		name := strings.TrimSpace(args.Name)
		if name == "" {
			return errResult("skill name is required"), getSkillOutput{}, nil
		}
		normName := strings.ReplaceAll(name, "_", "-")
		file := strings.TrimSpace(args.File)
		if file == "" {
			file = "SKILL.md"
		}
		skills, err := allSkills(ctx)
		if err != nil {
			return errResult("load skills: " + err.Error()), getSkillOutput{}, nil
		}
		for _, sk := range skills {
			skName := sk.entry.Frontmatter["name"]
			if skName != name && skName != normName {
				continue
			}
			data, ok := sk.files[file]
			if !ok {
				return errResult(fmt.Sprintf("skill %q has no file %q", skName, file)), getSkillOutput{}, nil
			}
			return &mcp.CallToolResult{}, getSkillOutput{
				Name:    skName,
				URI:     skillURI(skName, file),
				Content: string(data),
			}, nil
		}
		return errResult(fmt.Sprintf("unknown skill %q", name)), getSkillOutput{}, nil
	})
}

type skillEntry struct {
	URI         string            `json:"uri"`
	Frontmatter map[string]string `json:"frontmatter"`
	Resources   []skillFile       `json:"resources"`
}

type skillFile struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

func newSkillEntry(sk embeddedSkill) (skillEntry, error) {
	data, err := skillsFS.ReadFile("skills/" + sk.File)
	if err != nil {
		return skillEntry{}, err
	}
	uri := skillURI(sk.Name, "SKILL.md")
	sum := sha256.Sum256(data)
	return skillEntry{
		URI: uri,
		Frontmatter: map[string]string{
			"name":        sk.Name,
			"description": sk.Description,
		},
		Resources: []skillFile{{
			URI:    uri,
			Digest: "sha256:" + hex.EncodeToString(sum[:]),
			Size:   len(data),
		}},
	}, nil
}

type skillsListResult struct {
	ResultType string       `json:"resultType"`
	Skills     []skillEntry `json:"skills"`
	TTLMs      int64        `json:"ttlMs"`
	CacheScope string       `json:"cacheScope"`
}

type skillsGetParams struct {
	URI string `json:"uri"`
}

type skillsGetResult struct {
	ResultType string     `json:"resultType"`
	Skill      skillEntry `json:"skill"`
	TTLMs      int64      `json:"ttlMs"`
	CacheScope string     `json:"cacheScope"`
}

func skillsList(ctx context.Context) (any, error) {
	skills, err := allSkills(ctx)
	if err != nil {
		return nil, &jsonrpc.Error{Code: -32603, Message: err.Error()}
	}
	res := skillsListResult{
		ResultType: "complete",
		Skills:     make([]skillEntry, 0, len(skills)),
		TTLMs:      skillsTTLMs,
		CacheScope: "public",
	}
	for _, sk := range skills {
		res.Skills = append(res.Skills, sk.entry)
	}
	return res, nil
}

func skillsGet(ctx context.Context, params json.RawMessage) (any, error) {
	var p skillsGetParams
	if err := json.Unmarshal(params, &p); err != nil || p.URI == "" {
		return nil, &jsonrpc.Error{Code: -32602, Message: "skills/get: uri is required"}
	}
	skills, err := allSkills(ctx)
	if err != nil {
		return nil, &jsonrpc.Error{Code: -32603, Message: err.Error()}
	}
	for _, sk := range skills {
		if sk.entry.URI != p.URI {
			continue
		}
		return skillsGetResult{
			ResultType: "complete",
			Skill:      sk.entry,
			TTLMs:      skillsTTLMs,
			CacheScope: "public",
		}, nil
	}
	return nil, &jsonrpc.Error{Code: -32602, Message: fmt.Sprintf("skills/get: unknown skill %q", p.URI)}
}

// SkillsTransport returns a transport whose connections answer the
// skills/list and skills/get requests of the MCP Skills extension and pass
// every other message through to t.
func SkillsTransport(t mcp.Transport) mcp.Transport {
	return skillsTransport{t}
}

type skillsTransport struct {
	mcp.Transport
}

func (t skillsTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	c, err := t.Transport.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return skillsConn{c}, nil
}

type skillsConn struct {
	mcp.Connection
}

func (c skillsConn) Read(ctx context.Context) (jsonrpc.Message, error) {
	for {
		msg, err := c.Connection.Read(ctx)
		if err != nil {
			return nil, err
		}
		req, ok := msg.(*jsonrpc.Request)
		if !ok || !req.IsCall() {
			return msg, nil
		}
		var result any
		switch req.Method {
		case "skills/list":
			result, err = skillsList(ctx)
		case "skills/get":
			result, err = skillsGet(ctx, req.Params)
		default:
			return msg, nil
		}
		resp := &jsonrpc.Response{ID: req.ID, Error: err}
		if err == nil {
			if resp.Result, err = json.Marshal(result); err != nil {
				return nil, fmt.Errorf("marshal %s result: %w", req.Method, err)
			}
		}
		if err := c.Connection.Write(ctx, resp); err != nil {
			return nil, err
		}
	}
}
