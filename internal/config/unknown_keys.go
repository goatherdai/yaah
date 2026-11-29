package config

import (
	"fmt"
	"os"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

// warnUnknownConfigKeys reports keys the decoder would silently drop. The
// config structs are the source of truth for what is known: walking the raw
// YAML against Config means a renamed or mis-nested stanza gets a warning
// without maintaining a second list of valid keys.
//
// A few keys are deliberately silent: `tui` and `agents.default.small_model`
// already have their own, more specific warnings, and the supervised_task
// keys are dead after their deprecation window and must behave like any other
// unknown key (pinned by TestLoad_removedSupervisedKeysAreSilentlyDead).
func warnUnknownConfigKeys(data []byte) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil || len(doc.Content) == 0 {
		return
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return
	}
	var lines []string
	walkUnknownKeys(root, reflect.TypeOf(Config{}), "", &lines)
	for _, line := range lines {
		fmt.Fprintln(stderr(), line)
	}
}

// stderr is a seam so tests can capture warnings without swapping os.Stderr.
var stderr = func() *os.File { return os.Stderr }

func walkUnknownKeys(node *yaml.Node, typ reflect.Type, path string, out *[]string) {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if node == nil || node.Kind == yaml.AliasNode {
		return
	}

	switch typ.Kind() {
	case reflect.Struct:
		if node.Kind != yaml.MappingNode {
			return
		}
		known := structYAMLFields(typ)
		for i := 0; i+1 < len(node.Content); i += 2 {
			key, value := node.Content[i], node.Content[i+1]
			name := key.Value
			childPath := joinConfigPath(path, name)
			if fieldType, ok := known[name]; ok {
				walkUnknownKeys(value, fieldType, childPath, out)
				continue
			}
			if silentUnknownKey(name, childPath) {
				continue
			}
			line := fmt.Sprintf("warning: unknown config key %q is ignored", childPath)
			if hint := misplacedKeyHint(typ, name, path); hint != "" {
				line += fmt.Sprintf("; did you mean %q?", hint)
			}
			*out = append(*out, line)
		}

	case reflect.Map:
		if node.Kind != yaml.MappingNode {
			return
		}
		for i := 0; i+1 < len(node.Content); i += 2 {
			walkUnknownKeys(node.Content[i+1], typ.Elem(), joinConfigPath(path, node.Content[i].Value), out)
		}

	case reflect.Slice, reflect.Array:
		if node.Kind != yaml.SequenceNode {
			return
		}
		for _, elem := range node.Content {
			walkUnknownKeys(elem, typ.Elem(), path, out)
		}
	}
}

// structYAMLFields maps a struct's YAML key names to their field types.
func structYAMLFields(typ reflect.Type) map[string]reflect.Type {
	fields := make(map[string]reflect.Type, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		name, ok := yamlFieldName(field)
		if !ok || name == "-" {
			continue
		}
		fields[name] = field.Type
	}
	return fields
}

func yamlFieldName(field reflect.StructField) (string, bool) {
	tag := field.Tag.Get("yaml")
	if tag == "" {
		return strings.ToLower(field.Name), true
	}
	name, _, _ := strings.Cut(tag, ",")
	if name == "" {
		return strings.ToLower(field.Name), true
	}
	return name, true
}

func joinConfigPath(parent, key string) string {
	if parent == "" {
		return key
	}
	return parent + "." + key
}

func silentUnknownKey(name, path string) bool {
	if strings.HasPrefix(name, "supervised") {
		return true
	}
	switch path {
	case "tui", "agents.default.small_model":
		return true
	}
	return false
}

// misplacedKeyHint looks one level down for the unknown key: the reported
// case was `acp_agents:` and `roles:` indented under `agents:` instead of
// `agents.subagent:`.
func misplacedKeyHint(parent reflect.Type, name, prefix string) string {
	for i := 0; i < parent.NumField(); i++ {
		field := parent.Field(i)
		childName, ok := yamlFieldName(field)
		if !ok || childName == "-" || childName == name {
			continue
		}
		child := field.Type
		for child.Kind() == reflect.Pointer {
			child = child.Elem()
		}
		found := false
		switch child.Kind() {
		case reflect.Struct:
			for j := 0; j < child.NumField(); j++ {
				nested, ok := yamlFieldName(child.Field(j))
				if ok && nested == name {
					found = true
					break
				}
			}
		case reflect.Map:
			elem := child.Elem()
			for elem.Kind() == reflect.Pointer {
				elem = elem.Elem()
			}
			if elem.Kind() == reflect.Struct {
				for j := 0; j < elem.NumField(); j++ {
					nested, ok := yamlFieldName(elem.Field(j))
					if ok && nested == name {
						found = true
						break
					}
				}
			}
		}
		if found {
			return joinConfigPath(joinConfigPath(prefix, childName), name)
		}
	}
	return ""
}
