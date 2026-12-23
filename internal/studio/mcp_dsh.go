package studio

import (
	"bytes"
	"errors"
	"io"
	"slices"

	"go.yaml.in/yaml/v3"
)

const dshMCPClient = "@deepseek-ai/dsh-mcp-client"

type dshMCPConfig struct {
	ServerName string `yaml:"serverName"`
	Transport  string
	Command    string
	Args       []string
}

// The home patch applies to all Harness profiles. Keep unrelated plugins and !!js tags intact.
type dshPatch struct {
	root        yaml.Node
	row, plugin int
	config      *yaml.Node
	server      dshMCPConfig
}

func dshField(node *yaml.Node, key string) *yaml.Node {
	if node != nil && node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Value == key {
				return node.Content[i+1]
			}
		}
	}
	return nil
}

func parseDSHPatch(raw []byte) (dshPatch, error) {
	var p dshPatch
	var doc yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	err := dec.Decode(&doc)
	if err == io.EOF {
		p.root.Kind = yaml.SequenceNode
		return p, nil
	}
	if err != nil || doc.Content[0].Kind != yaml.SequenceNode || dec.Decode(new(yaml.Node)) != io.EOF {
		return p, errors.New("DeepSeek Harness 配置应为单个 YAML 列表，未修改文件")
	}
	p.root = *doc.Content[0]
	for i, row := range p.root.Content {
		insert := dshField(row, "insert")
		if insert == nil || insert.Kind != yaml.SequenceNode {
			continue
		}
		for j, plugin := range insert.Content {
			name, id := dshField(plugin, "name"), dshField(plugin, "id")
			client := name != nil && name.Value == dshMCPClient
			cfg := dshField(plugin, "config")
			server := dshField(cfg, "serverName")
			if !client || server == nil || server.Value != "knooo" {
				if id != nil && id.Value == "mcp-knooo" {
					return p, errors.New("DeepSeek Harness 的 mcp-knooo 标识已被占用，未修改文件")
				}
				continue
			}
			if p.config != nil || cfg.Decode(&p.server) != nil || p.server.Transport != "stdio" {
				return p, errors.New("DeepSeek Harness 中已有冲突的 Knooo 配置，未修改文件")
			}
			p.row, p.plugin, p.config = i, j, cfg
		}
	}
	return p, nil
}

func writeDSHMCPServer(raw []byte, exe string, args []string, enabled bool) ([]byte, error) {
	p, err := parseDSHPatch(raw)
	if err != nil {
		return nil, err
	}
	switch {
	case !enabled && p.config == nil:
		return raw, nil
	case !enabled:
		row := p.root.Content[p.row]
		insert := dshField(row, "insert")
		insert.Content = slices.Delete(insert.Content, p.plugin, p.plugin+1)
		if len(insert.Content) == 0 && len(row.Content) == 2 {
			p.root.Content = slices.Delete(p.root.Content, p.row, p.row+1)
		}
	case p.config == nil:
		var row yaml.Node
		entry := map[string]any{
			"id": "mcp-knooo", "name": dshMCPClient,
			"config": dshMCPConfig{ServerName: "knooo", Transport: "stdio", Command: exe, Args: args},
		}
		if err := row.Encode(map[string]any{"insert": []any{entry}}); err != nil {
			return nil, err
		}
		p.root.Content = append(p.root.Content, &row)
	default:
		for key, value := range map[string]any{"command": exe, "args": args} {
			field := dshField(p.config, key)
			if field == nil {
				field = new(yaml.Node)
				p.config.Content = append(p.config.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, field)
			}
			if err := field.Encode(value); err != nil {
				return nil, err
			}
		}
	}
	var out bytes.Buffer
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&p.root); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
