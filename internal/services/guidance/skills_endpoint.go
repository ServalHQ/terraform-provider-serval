package guidance

import (
	"net/http"
	"strings"

	"github.com/ServalHQ/serval-go"
	"github.com/ServalHQ/serval-go/option"
)

// The public API renamed guidances to skills. /v2/guidances is the legacy
// path; /v2/skills takes the same request bodies and list parameters and
// returns the same fields (plus skillType).
//
// serval-go v0.23.0 only knows /v2/guidances, so we keep using its
// GuidanceService and rewrite the path on the way out.
const (
	legacyPathSegment = "/v2/guidances"
	skillsPathSegment = "/v2/skills"
)

// UseSkillsEndpoint makes every call through client.Guidances, including
// next-page requests, go to /v2/skills instead of /v2/guidances. Call it once,
// right after the client is built and before it is shared.
func UseSkillsEndpoint(client *serval.Client) {
	client.Guidances.Options = append(client.Guidances.Options, option.WithMiddleware(skillsPathMiddleware))
}

func skillsPathMiddleware(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
	if req != nil && req.URL != nil {
		req.URL.Path = rewriteToSkills(req.URL.Path)
		if req.URL.RawPath != "" {
			req.URL.RawPath = rewriteToSkills(req.URL.RawPath)
		}
	}
	return next(req)
}

// rewriteToSkills swaps the /v2/guidances segment for /v2/skills. It only
// matches a whole segment, so a base URL with its own path prefix still works.
func rewriteToSkills(path string) string {
	i := strings.Index(path, legacyPathSegment)
	if i < 0 {
		return path
	}
	rest := path[i+len(legacyPathSegment):]
	if rest != "" && rest[0] != '/' {
		return path
	}
	return path[:i] + skillsPathSegment + rest
}
