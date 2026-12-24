package sdlcaudit

import (
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

var httpMethods = []string{"get", "post", "put", "patch", "delete", "head", "options"}

func isOpenAPI(rel string) bool {
	return hasExt(rel, ".yaml", ".yml", ".json") && (strings.Contains(strings.ToLower(rel), "openapi") || strings.Contains(strings.ToLower(rel), "swagger"))
}

func readOpenAPI(rel, text string) []Item {
	var doc yaml.Node
	if yaml.Unmarshal([]byte(text), &doc) != nil || len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	base := ""
	if n := child(root, "basePath"); n != nil {
		base = n.Value
	}
	var out []Item
	paths := child(root, "paths")
	if paths == nil {
		return nil
	}
	for i := 0; i+1 < len(paths.Content); i += 2 {
		route, ops := paths.Content[i], paths.Content[i+1]
		for j := 0; j+1 < len(ops.Content); j += 2 {
			method, op := ops.Content[j], ops.Content[j+1]
			if !slices.Contains(httpMethods, method.Value) {
				continue
			}
			detail := map[string]string{"from": "openapi"}
			if codes := child(op, "responses"); codes != nil {
				var list []string
				for k := 0; k < len(codes.Content); k += 2 {
					list = append(list, codes.Content[k].Value)
				}
				detail["codes"] = strings.Join(list, ",")
			}
			var params []string
			for _, holder := range []*yaml.Node{ops, op} {
				if ps := child(holder, "parameters"); ps != nil {
					for _, p := range ps.Content {
						if n := child(p, "name"); n != nil {
							params = append(params, n.Value)
						}
					}
				}
			}
			if len(params) > 0 {
				detail["params"] = strings.Join(params, ",")
			}
			out = append(out, Item{Kind: "api", Key: apiKey(method.Value, joinPath(base, route.Value)), File: rel, Line: method.Line, Detail: detail})
		}
	}
	return out
}

func child(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}
