package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	backlog "github.com/takuji/backlog-api-client-go"
)

func apiFields(flags map[string][]string, in io.Reader) (backlog.Params, error) {
	params := backlog.Params{}
	var stdin []byte
	var readStdin bool
	for _, name := range []string{"field", "raw-field"} {
		for _, pair := range flags[name] {
			key, value, ok := strings.Cut(pair, "=")
			key, array := strings.CutSuffix(key, "[]")
			if !ok || key == "" {
				return nil, fmt.Errorf("--%s expects key=value", name)
			}
			if ref, ok := strings.CutPrefix(value, "@"); ok && name == "field" {
				var content []byte
				var err error
				switch ref {
				case "":
					return nil, errors.New("use @path or @- to read a field")
				case "-":
					if !readStdin {
						stdin, err = io.ReadAll(in)
						readStdin = true
					}
					content = stdin
				default:
					content, err = os.ReadFile(ref)
				}
				if err != nil {
					return nil, fmt.Errorf("read field %q: %w", key, err)
				}
				value = string(content)
			}
			// Backlog receives form data, so the original spelling is the wire value.
			switch previous := params[key].(type) {
			case []string:
				params[key] = append(previous, value)
			case string:
				params[key] = []string{previous, value}
			default:
				if array {
					params[key] = []string{value}
				} else {
					params[key] = value
				}
			}
		}
	}
	return params, nil
}

func projectIDs(ctx context.Context, client *backlog.Client, value string) ([]int64, error) {
	var ids []int64
	for project := range strings.SplitSeq(value, ",") {
		project = strings.TrimSpace(project)
		if project == "" {
			return nil, errors.New("--project contains an empty project key")
		}
		id, err := strconv.ParseInt(project, 10, 64)
		if err != nil {
			entry, err := client.GetProject(ctx, project)
			if err != nil {
				return nil, err
			}
			id = entry.ID
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func request(ctx context.Context, client *backlog.Client, method, path string, params backlog.Params, silent bool) (json.RawMessage, error) {
	if path == "" {
		return nil, errors.New("API endpoint is empty")
	}
	resp, err := client.Do(ctx, method, path, params)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if silent {
		_, err := io.Copy(io.Discard, resp.Body)
		return nil, err
	}
	data, err := io.ReadAll(resp.Body)
	return bytes.TrimSpace(data), err
}

func output(out io.Writer, data json.RawMessage, fields string) error {
	var result any = data
	if fields != "" {
		keys := strings.Split(fields, ",")
		filter := func(data json.RawMessage) (map[string]json.RawMessage, error) {
			var object map[string]json.RawMessage
			if err := json.Unmarshal(data, &object); err != nil {
				return nil, err
			}
			selected := make(map[string]json.RawMessage)
			for _, key := range keys {
				key = strings.TrimSpace(key)
				if value, ok := object[key]; ok {
					selected[key] = value
				}
			}
			return selected, nil
		}
		if data[0] == '[' {
			var entries []json.RawMessage
			if err := json.Unmarshal(data, &entries); err != nil {
				return err
			}
			selected := make([]map[string]json.RawMessage, 0, len(entries))
			for _, entry := range entries {
				object, err := filter(entry)
				if err != nil {
					return err
				}
				selected = append(selected, object)
			}
			result = selected
		} else {
			object, err := filter(data)
			if err != nil {
				return err
			}
			result = object
		}
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(result)
}
