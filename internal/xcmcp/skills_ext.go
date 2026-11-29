package xcmcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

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
// MCP resource. The exact embedded bytes are served so that skills/list SHA-256
// digests match the resource body.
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

func skillsList() (any, error) {
	res := skillsListResult{
		ResultType: "complete",
		Skills:     make([]skillEntry, 0, len(embeddedSkills)),
		TTLMs:      skillsTTLMs,
		CacheScope: "public",
	}
	for _, sk := range embeddedSkills {
		e, err := newSkillEntry(sk)
		if err != nil {
			return nil, &jsonrpc.Error{Code: -32603, Message: err.Error()}
		}
		res.Skills = append(res.Skills, e)
	}
	return res, nil
}

func skillsGet(params json.RawMessage) (any, error) {
	var p skillsGetParams
	if err := json.Unmarshal(params, &p); err != nil || p.URI == "" {
		return nil, &jsonrpc.Error{Code: -32602, Message: "skills/get: uri is required"}
	}
	for _, sk := range embeddedSkills {
		if skillURI(sk.Name, "SKILL.md") != p.URI {
			continue
		}
		e, err := newSkillEntry(sk)
		if err != nil {
			return nil, &jsonrpc.Error{Code: -32603, Message: err.Error()}
		}
		return skillsGetResult{
			ResultType: "complete",
			Skill:      e,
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
			result, err = skillsList()
		case "skills/get":
			result, err = skillsGet(req.Params)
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
