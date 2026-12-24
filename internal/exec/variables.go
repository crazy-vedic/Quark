package exec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/crazy-vedic/quark/internal/domain"
)

// EnvResolver is the minimum interface needed to resolve environment variables.
// *store.Store satisfies this through duck typing.
type EnvResolver interface {
	GetCollection(ctx context.Context, id string) (*domain.Collection, error)
	GetEnvironment(ctx context.Context, id string) (*domain.Environment, error)
	GetGlobalEnvironment(ctx context.Context) (*domain.Environment, error)
	GetActiveEnvironment(ctx context.Context, collectionID string) (string, error)
	ListCollectionEnvironments(
		ctx context.Context,
		collectionID string,
	) ([]*domain.Environment, error)
}

// ErrUnresolvedVariable is returned when a {{VAR}} placeholder has no match
// in the collection or global environment.
var ErrUnresolvedVariable = errors.New("unresolved variable")

var (
	// ErrEnvironmentResolution classifies failures that occur before interpolation.
	ErrEnvironmentResolution = errors.New("environment resolution")
	// ErrCollectionHierarchy classifies missing, inconsistent, or cyclic ancestry.
	ErrCollectionHierarchy = errors.New("invalid collection hierarchy")
	// ErrEnvironmentOwnership classifies an environment returned for the wrong scope.
	ErrEnvironmentOwnership = errors.New("invalid environment ownership")
	// ErrMissingDefaultEnvironment classifies a violated collection invariant.
	ErrMissingDefaultEnvironment = errors.New("missing default environment")
)

// EnvironmentScope is one validated collection layer and its environments.
// LoadEnvironmentHierarchy returns scopes ordered from root to the requested child.
type EnvironmentScope struct {
	Collection   *domain.Collection
	Environments []*domain.Environment
}

// LoadEnvironmentHierarchy loads and validates collection scopes from root to child.
func LoadEnvironmentHierarchy(
	ctx context.Context,
	r EnvResolver,
	collectionID string,
) ([]EnvironmentScope, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: nil resolver", ErrEnvironmentResolution)
	}
	if collectionID == "" {
		return nil, fmt.Errorf("%w: empty collection ID", ErrCollectionHierarchy)
	}

	seen := make(map[string]struct{})
	var reversed []EnvironmentScope
	for currentID := collectionID; currentID != ""; {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf(
				"%w: load collection %q: %w",
				ErrEnvironmentResolution,
				currentID,
				err,
			)
		}
		if _, ok := seen[currentID]; ok {
			return nil, fmt.Errorf("%w: cycle at collection %q", ErrCollectionHierarchy, currentID)
		}
		seen[currentID] = struct{}{}

		collection, err := r.GetCollection(ctx, currentID)
		if err != nil {
			return nil, fmt.Errorf(
				"%w: get collection %q: %w",
				ErrCollectionHierarchy,
				currentID,
				err,
			)
		}
		if collection == nil || collection.ID != currentID {
			return nil, fmt.Errorf(
				"%w: lookup for %q returned inconsistent collection",
				ErrCollectionHierarchy,
				currentID,
			)
		}
		environments, err := r.ListCollectionEnvironments(ctx, currentID)
		if err != nil {
			return nil, fmt.Errorf(
				"%w: list environments for collection %q: %w",
				ErrEnvironmentResolution,
				currentID,
				err,
			)
		}
		for _, environment := range environments {
			if environment == nil || environment.CollectionID != currentID {
				return nil, fmt.Errorf(
					"%w: collection %q returned an environment owned by another scope",
					ErrEnvironmentOwnership,
					currentID,
				)
			}
		}
		reversed = append(
			reversed,
			EnvironmentScope{Collection: collection, Environments: environments},
		)
		currentID = collection.ParentID
	}

	scopes := make([]EnvironmentScope, len(reversed))
	for i := range reversed {
		scopes[len(reversed)-1-i] = reversed[i]
	}
	return scopes, nil
}

// templateRE matches a {{VAR}} placeholder or an escaped \{{. Only the two
// characters \{{ are the escape; the text after them is left alone.
var templateRE = regexp.MustCompile(`\\\{\{|\{\{([^}]+)\}\}`)

// dynamicVariables are the Postman-compatible $ variables. Each use is
// evaluated when it is substituted, so two {{$guid}} in one request differ.
var dynamicVariables = map[string]func() string{
	"$guid":         uuid.NewString,
	"$randomUUID":   uuid.NewString,
	"$timestamp":    func() string { return strconv.FormatInt(time.Now().Unix(), 10) },
	"$isoTimestamp": func() string { return time.Now().UTC().Format(isoTimestampLayout) },
	// Test data like Postman's $randomInt, not a secret.
	"$randomInt": func() string { return strconv.Itoa(rand.IntN(1001)) }, //nolint:gosec // G404: not security-sensitive
}

// isoTimestampLayout is ISO 8601 in UTC with milliseconds, as Postman prints it.
const isoTimestampLayout = "2006-01-02T15:04:05.000Z07:00"

// InterpolateRequest replaces {{VAR}} placeholders in req using the provided
// environment variables. Collection variables take precedence over global variables.
// Returns a new domain.Request with substitutions applied; the input is not modified.
// Returns ErrUnresolvedVariable if any placeholder cannot be resolved.
func InterpolateRequest(
	req *domain.Request,
	colEnv, globalEnv map[string]string,
) (*domain.Request, error) {
	return InterpolateRequestWithOverrides(req, nil, nil, colEnv, globalEnv)
}

// InterpolateRequestWithOverrides extends interpolation with CLI-provided overrides.
// Positional arguments are exposed as {{1}}, {{2}}, etc. Named overrides take precedence
// over collection and global envs. Fallback syntax {{1|merchant_id}} tries candidates
// from left to right and errors only if none resolve. Postman dynamic variables such as
// {{$guid}} always resolve. An escaped \{{ is sent as a literal {{.
func InterpolateRequestWithOverrides(
	req *domain.Request,
	positionals []string,
	named, colEnv, globalEnv map[string]string,
) (*domain.Request, error) {
	return Interpolate(req, Variables{
		Positionals: positionals, Named: named, Collection: colEnv, Global: globalEnv,
	})
}

// Interpolate is InterpolateRequestWithOverrides for all variable sources. The
// result records which of its values must not be stored (domain.Request.External).
func Interpolate(req *domain.Request, vars Variables) (*domain.Request, error) {
	if req == nil {
		return nil, errors.New("interpolate: nil request")
	}
	// Path placeholders go first so that their values can use {{variables}}.
	withPath, err := ApplyPathParams(req)
	if err != nil {
		return nil, fmt.Errorf("interpolate: %w", err)
	}
	req = withPath

	external := newExternalTokens()
	out, err := interpolateFields(req, newPlaceholderResolver(vars, external))
	if err != nil {
		if errors.Is(err, ErrUnresolvedVariable) && vars.empty() {
			return nil, fmt.Errorf("%w (no environments active)", err)
		}
		return nil, err
	}
	return external.fill(out), nil
}

// interpolateFields returns a copy of req with URL, body, headers and auth
// config expanded. The input request is not modified.
func interpolateFields(req *domain.Request, resolve placeholderResolver) (*domain.Request, error) {
	out := copyRequest(req)
	var err error
	out.URL, err = expandTemplate(out.URL, resolve)
	if err != nil {
		return nil, fmt.Errorf("interpolate URL: %w", err)
	}
	// Body. A form body is urlencoded text, so each substituted value is
	// escaped: a value with '&' or a space must not change the fields.
	bodyResolve := resolve
	if out.BodyType == domain.BodyTypeFormURLEncoded {
		bodyResolve = func(expr string) (string, bool) {
			value, ok := resolve(expr)
			return domain.EncodeFormValue(value), ok
		}
	}
	switch out.BodyType {
	case domain.BodyTypeGraphQL:
		out.Body, err = substituteGraphQLBody(out.Body, resolve)
	case domain.BodyTypeMultipart:
		out.Body, err = substituteMultipartBody(out.Body, resolve)
	default:
		out.Body, err = expandTemplate(out.Body, bodyResolve)
	}
	if err != nil {
		return nil, fmt.Errorf("interpolate body: %w", err)
	}
	out.Headers, err = substituteHeaders(out.Headers, resolve)
	if err != nil {
		return nil, fmt.Errorf("interpolate headers: %w", err)
	}
	out.AuthConfig, err = substituteAuthConfig(out.AuthConfig, resolve)
	if err != nil {
		return nil, fmt.Errorf("interpolate auth config: %w", err)
	}
	return out, nil
}

type placeholderResolver func(expr string) (string, bool)

// newPlaceholderResolver resolves placeholders from vars. An external value is
// not returned itself: external gives a token for it.
func newPlaceholderResolver(vars Variables, external *externalTokens) placeholderResolver {
	return func(expr string) (string, bool) {
		candidates := strings.Split(expr, "|")
		for i, candidate := range candidates {
			if len(candidates) > 1 || i > 0 {
				candidate = strings.TrimSpace(candidate)
			}
			if candidate == "" {
				continue
			}
			if idx, ok := parsePositionalIndex(candidate); ok {
				if idx <= len(vars.Positionals) {
					return vars.Positionals[idx-1], true
				}
				continue
			}
			if gen, ok := dynamicVariables[candidate]; ok {
				return gen(), true
			}
			if val, isExternal, ok := vars.lookup(candidate); ok {
				if isExternal {
					return external.add(candidate, val), true
				}
				return val, true
			}
		}
		return "", false
	}
}

func parsePositionalIndex(candidate string) (int, bool) {
	idx, err := strconv.Atoi(candidate)
	if err != nil || idx <= 0 {
		return 0, false
	}
	return idx, true
}

// expandTemplate returns s with each {{VAR}} replaced by its resolved value and
// each \{{ replaced by a literal {{. It returns ErrUnresolvedVariable for the
// first placeholder that resolve cannot satisfy.
func expandTemplate(s string, resolve placeholderResolver) (string, error) {
	if !strings.Contains(s, "{{") {
		return s, nil
	}
	var unresolved string
	out := templateRE.ReplaceAllStringFunc(s, func(match string) string {
		if match == `\{{` {
			return "{{"
		}
		expr := match[2 : len(match)-2] // strip {{ and }}
		val, ok := resolve(expr)
		if !ok {
			if unresolved == "" {
				unresolved = expr
			}
			return match // leave unresolved placeholder as-is; the error reports it
		}
		return val
	})
	if unresolved != "" {
		return "", fmt.Errorf("%w: %q", ErrUnresolvedVariable, unresolved)
	}
	return out, nil
}

// substituteHeaders parses the JSON header map, substitutes values, and re-serializes.
// substituteGraphQLBody substitutes {{variables}} in the query and in the
// variables text. Both are text, so values are not escaped; a value placed in
// the variables must keep them valid JSON.
func substituteGraphQLBody(stored string, resolve placeholderResolver) (string, error) {
	body, err := domain.ParseGraphQLBody(stored)
	if err != nil {
		return "", err
	}
	if body.Query, err = expandTemplate(body.Query, resolve); err != nil {
		return "", err
	}
	if body.Variables, err = expandTemplate(body.Variables, resolve); err != nil {
		return "", err
	}
	return domain.MarshalGraphQLBody(body)
}

// substituteMultipartBody substitutes {{variables}} in each text of a
// multipart body: field names and values, file paths and file names. The
// texts are not escaped, since multipart bodies are not urlencoded.
func substituteMultipartBody(stored string, resolve placeholderResolver) (string, error) {
	parts, err := domain.ParseMultipartParts(stored)
	if err != nil {
		return "", err
	}
	if len(parts) == 0 {
		return stored, nil
	}
	for i := range parts {
		for _, field := range []*string{
			&parts[i].Name, &parts[i].Value, &parts[i].File, &parts[i].Filename, &parts[i].ContentType,
		} {
			if *field, err = expandTemplate(*field, resolve); err != nil {
				return "", err
			}
		}
	}
	return domain.MarshalMultipartParts(parts)
}

func substituteHeaders(headersJSON string, resolve placeholderResolver) (string, error) {
	if headersJSON == "" || headersJSON == "{}" || !strings.Contains(headersJSON, "{{") {
		return headersJSON, nil
	}

	// Header values are either plain strings or, in the array-valued
	// representation used for multi-value headers, lists of strings.
	var headers map[string]any
	if err := json.Unmarshal([]byte(headersJSON), &headers); err != nil {
		// Malformed JSON — don't fail; return as-is and let the caller handle it.
		return headersJSON, nil
	}

	for key, raw := range headers {
		switch value := raw.(type) {
		case string:
			expanded, err := expandTemplate(value, resolve)
			if err != nil {
				return "", err
			}
			headers[key] = expanded
		case []any:
			for i, item := range value {
				str, ok := item.(string)
				if !ok {
					continue
				}
				expanded, err := expandTemplate(str, resolve)
				if err != nil {
					return "", err
				}
				value[i] = expanded
			}
		}
	}

	b, err := json.Marshal(headers)
	if err != nil {
		return "", fmt.Errorf("marshal headers: %w", err)
	}
	return string(b), nil
}

func substituteAuthConfig(authConfigJSON string, resolve placeholderResolver) (string, error) {
	if authConfigJSON == "" || authConfigJSON == "{}" || !strings.Contains(authConfigJSON, "{{") {
		return authConfigJSON, nil
	}

	var cfg map[string]string
	if err := json.Unmarshal([]byte(authConfigJSON), &cfg); err != nil {
		return authConfigJSON, nil
	}

	for key, value := range cfg {
		expanded, err := expandTemplate(value, resolve)
		if err != nil {
			return "", err
		}
		cfg[key] = expanded
	}

	b, err := json.Marshal(cfg)
	if err != nil {
		return "", fmt.Errorf("marshal auth config: %w", err)
	}
	return string(b), nil
}

// ResolveEnvVars resolves environment variables with each collection's own
// active environment. The merge order is Global, then, from root to child,
// each collection's default environment followed by its active environment.
// A missing active selection means that collection contributes only default.
func ResolveEnvVars(
	ctx context.Context,
	r EnvResolver,
	collectionID string,
) (colEnv, globalEnv map[string]string, err error) {
	if r == nil {
		return nil, nil, fmt.Errorf("%w: nil resolver", ErrEnvironmentResolution)
	}

	global, err := r.GetGlobalEnvironment(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: read Global: %w", ErrEnvironmentResolution, err)
	}
	if global == nil || !global.IsGlobal() {
		return nil, nil, fmt.Errorf("%w: Global has invalid ownership", ErrEnvironmentOwnership)
	}
	globalEnv, err = global.DecodeVars()
	if err != nil {
		return nil, nil, fmt.Errorf("%w: decode Global: %w", ErrEnvironmentResolution, err)
	}

	if collectionID == "" {
		// A scratch request belongs to no collection, so only Global applies.
		return make(map[string]string), globalEnv, nil
	}

	scopes, err := LoadEnvironmentHierarchy(ctx, r, collectionID)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrEnvironmentResolution, err)
	}

	colEnv = make(map[string]string)
	for _, scope := range scopes {
		byName := make(map[string][]*domain.Environment)
		for _, environment := range scope.Environments {
			byName[environment.Name] = append(byName[environment.Name], environment)
		}
		defaults := byName["default"]
		if len(defaults) == 0 {
			return nil, nil, fmt.Errorf(
				"%w: collection %q",
				ErrMissingDefaultEnvironment,
				scope.Collection.ID,
			)
		}
		if len(defaults) > 1 {
			return nil, nil, fmt.Errorf(
				"%w: duplicate default environments in collection %q",
				ErrEnvironmentResolution,
				scope.Collection.ID,
			)
		}
		if err := mergeEnvironmentVars(colEnv, defaults[0], scope.Collection.ID); err != nil {
			return nil, nil, err
		}
		activeID, activeErr := r.GetActiveEnvironment(ctx, scope.Collection.ID)
		if activeErr != nil {
			return nil, nil, fmt.Errorf(
				"%w: read active environment for collection %q: %w",
				ErrEnvironmentResolution,
				scope.Collection.ID,
				activeErr,
			)
		}
		if activeID == "" {
			continue
		}
		active, activeErr := r.GetEnvironment(ctx, activeID)
		if activeErr != nil {
			return nil, nil, fmt.Errorf(
				"%w: read active environment %q for collection %q: %w",
				ErrEnvironmentResolution,
				activeID,
				scope.Collection.ID,
				activeErr,
			)
		}
		if active == nil || active.CollectionID != scope.Collection.ID {
			return nil, nil, fmt.Errorf(
				"%w: active environment %q does not belong to collection %q",
				ErrEnvironmentOwnership,
				activeID,
				scope.Collection.ID,
			)
		}
		if active.Name != "default" {
			if err := mergeEnvironmentVars(colEnv, active, scope.Collection.ID); err != nil {
				return nil, nil, err
			}
		}
	}

	return colEnv, globalEnv, nil
}

func mergeEnvironmentVars(
	dst map[string]string,
	environment *domain.Environment,
	collectionID string,
) error {
	vars, err := environment.DecodeVars()
	if err != nil {
		return fmt.Errorf(
			"%w: decode environment %q in collection %q: %w",
			ErrEnvironmentResolution,
			environment.Name,
			collectionID,
			err,
		)
	}
	for key, value := range vars {
		dst[key] = value
	}
	return nil
}

// copyRequest returns a shallow copy of req. The string fields are immutable.
func copyRequest(req *domain.Request) *domain.Request {
	cp := *req
	return &cp
}
