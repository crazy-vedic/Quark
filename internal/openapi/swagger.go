package openapi

import (
	"strings"

	"github.com/crazy-vedic/quark/internal/domain"
)

// formKey is where upgradeSwagger stores a swaggerForm in every operation it
// has rewritten. A document cannot hold a value of that type itself.
const formKey = "x-quark-form"

const (
	jsonMedia      = "application/json"
	formMedia      = "application/x-www-form-urlencoded"
	multipartMedia = "multipart/form-data"
)

// swaggerForm holds the formData parameters of a Swagger 2.0 operation.
type swaggerForm struct {
	multipart bool
	params    []map[string]any
}

func isSwagger2(version string) bool { return version == "2.0" || version == "2" }

// upgradeSwagger rewrites a Swagger 2.0 document in place to the OpenAPI 3
// form that the converter reads. definitions and parameters stay where they
// are, so references to them still resolve.
func (c *converter) upgradeSwagger() {
	c.doc["servers"] = c.swaggerServers()
	schemes := map[string]any{}
	for name, raw := range asMap(c.doc["securityDefinitions"]) {
		scheme := asMap(raw)
		if str(scheme["type"]) == "basic" {
			scheme = map[string]any{"type": "http", "scheme": "basic"}
		}
		schemes[name] = scheme
	}
	c.doc["components"] = map[string]any{"securitySchemes": schemes}

	paths := asMap(c.doc["paths"])
	for _, path := range sortedKeys(paths) {
		item := c.deref(paths[path])
		if item == nil {
			continue
		}
		for _, method := range httpMethods {
			if op := asMap(item[method]); op != nil {
				c.upgradeOperation(strings.ToUpper(method)+" "+path, op, item)
			}
		}
	}
	// upgradeOperation has merged these into each operation. Two paths can
	// share an item through $ref, so drop them only when all are done.
	for _, path := range sortedKeys(paths) {
		if item := c.deref(paths[path]); item != nil {
			delete(item, "parameters")
		}
	}
}

// swaggerServers builds the server list from host, basePath and schemes.
func (c *converter) swaggerServers() []any {
	host, basePath := str(c.doc["host"]), str(c.doc["basePath"])
	if basePath != "" && !strings.HasPrefix(basePath, "/") {
		basePath = "/" + basePath
	}
	if host == "" {
		if strings.Trim(basePath, "/") == "" {
			return nil
		}
		return []any{map[string]any{"url": basePath}}
	}
	if strings.Contains(host, "://") { // not allowed, but seen in the wild
		return []any{map[string]any{"url": host + basePath}}
	}
	scheme := ""
	for _, raw := range sliceOf(c.doc["schemes"]) {
		if s := str(raw); scheme == "" || s == "https" {
			scheme = s
		}
	}
	if scheme == "" {
		scheme = "https"
		c.warn("document has no schemes; https is used for %s", BaseURLVar)
	}
	return []any{map[string]any{"url": scheme + "://" + host + basePath}}
}

// upgradeOperation splits the parameters of op, which in Swagger 2.0 also
// describe the body, into OpenAPI 3 parameters and a request body.
func (c *converter) upgradeOperation(label string, op, item map[string]any) {
	if _, ok := op[formKey].(swaggerForm); ok {
		return // two paths can refer to the same item
	}
	if _, ok := op["schemes"]; ok {
		c.warn("per-operation schemes are ignored; every request uses %s", BaseURLVar)
	}
	consumes := sliceOf(op["consumes"])
	if _, ok := op["consumes"]; !ok {
		consumes = sliceOf(c.doc["consumes"])
	}
	var params []any
	var form swaggerForm
	for _, p := range c.parameters(item, op) {
		switch str(p["in"]) {
		case "body":
			op["requestBody"] = map[string]any{"content": swaggerContent(p, consumes)}
		case "formData":
			form.params = append(form.params, upgradeParameter(p))
		default:
			format := str(p["collectionFormat"])
			if format != "" && format != "csv" {
				c.warn("%s: collectionFormat %q of parameter %q is not supported; "+
					"values are joined with commas", label, format, str(p["name"]))
			}
			params = append(params, upgradeParameter(p))
		}
	}
	op["parameters"] = params
	// Files need multipart. Otherwise it is used only when the operation does
	// not accept the simpler urlencoded form.
	form.multipart = hasMedia(consumes, multipartMedia) && !hasMedia(consumes, formMedia)
	for _, p := range form.params {
		form.multipart = form.multipart || isFileParam(p)
	}
	op[formKey] = form
}

func hasMedia(list []any, media string) bool {
	for _, raw := range list {
		if str(raw) == media {
			return true
		}
	}
	return false
}

// swaggerContent returns the OpenAPI 3 content of a body parameter.
func swaggerContent(p map[string]any, consumes []any) map[string]any {
	content := map[string]any{}
	for _, raw := range consumes {
		media := str(raw)
		if media == "" || strings.Contains(media, "*") {
			media = jsonMedia
		}
		content[media] = nil
	}
	if len(content) == 0 {
		content[jsonMedia] = nil
	}
	examples := asMap(p["x-examples"])
	for media := range content {
		mt := map[string]any{"schema": p["schema"]}
		if ex, ok := p["x-example"]; ok {
			mt["example"] = ex
		} else if ex, ok := examples[media]; ok {
			mt["example"] = ex
		}
		content[media] = mt
	}
	return content
}

// upgradeParameter moves the type of a parameter into a schema.
func upgradeParameter(p map[string]any) map[string]any {
	out := map[string]any{"name": p["name"], "in": p["in"], "required": p["required"]}
	if ex, ok := p["x-example"]; ok {
		out["example"] = ex
	} else if ex, ok := p["example"]; ok {
		out["example"] = ex
	}
	schema := map[string]any{}
	for _, key := range []string{"type", "default", "enum", "items"} {
		if v, ok := p[key]; ok {
			schema[key] = v
		}
	}
	out["schema"] = schema
	return out
}

func isFileParam(p map[string]any) bool {
	return str(asMap(p["schema"])["type"]) == "file"
}

// formBody sets the body of req from form parameters.
func (c *converter) formBody(label string, form swaggerForm, req *domain.Request) {
	var fields []domain.FormField
	var parts []domain.MultipartPart
	for _, p := range form.params {
		name := str(p["name"])
		if isFileParam(p) {
			c.warn("%s: file field %q has no file; add it to the body", label, name)
			continue
		}
		value := c.paramValue(p)
		fields = append(fields, domain.FormField{Key: name, Value: value})
		parts = append(parts, domain.MultipartPart{Name: name, Value: value})
	}
	if !form.multipart {
		req.BodyType, req.Body = domain.BodyTypeFormURLEncoded, domain.EncodeFormBody(fields)
		return
	}
	body, err := domain.MarshalMultipartParts(parts)
	if err != nil {
		c.warn("%s: multipart body not generated: %v", label, err)
	}
	req.BodyType, req.Body = domain.BodyTypeMultipart, body
}
