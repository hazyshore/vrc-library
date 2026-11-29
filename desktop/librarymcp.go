package main

// 给「AI 改模」接上素材库的 MCP（native/mcp.go）：桌面版是 MCP 客户端，凭素材清单凭证连素材库的 /mcp，不用另外填 Token。
//   - 每次对话开始时问素材库有哪些工具，不写死，素材库升级加了工具这里就有；
//   - 只接受标了 readOnlyHint 的工具：素材库以后加写操作，也不会不经确认就交给 AI；
//   - 连不上、没有凭证、素材库太旧时没有这些工具，别的功能照常。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const libraryMCPVersion = "2025-06-18"

type aiLibrary struct {
	base, token string
	tools       []aiTool
}

func (l *aiLibrary) tool(name string) *aiTool {
	if l == nil {
		return nil
	}
	for i := range l.tools {
		if l.tools[i].Name == name {
			return &l.tools[i]
		}
	}
	return nil
}

// rpc：素材库的 MCP 是无状态的，一个请求一条消息，不用先建会话。
func (l *aiLibrary) rpc(ctx context.Context, method string, params any) (json.RawMessage, error) {
	payload, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.base+"mcp", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+l.token)
	req.Header.Set("MCP-Protocol-Version", libraryMCPVersion)
	res, err := nasClient.Do(req)
	if err != nil {
		return nil, errors.New("连不上素材库")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return nil, errors.New("素材库的凭证失效了：在桌面版里打开一次素材库就会换新的")
	default:
		return nil, fmt.Errorf("素材库没有响应 MCP（%d）", res.StatusCode)
	}
	var out struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&out); err != nil {
		return nil, errors.New("素材库返回的内容看不懂")
	}
	if out.Error != nil {
		return nil, errors.New(out.Error.Message)
	}
	return out.Result, nil
}

func (l *aiLibrary) call(ctx context.Context, name string, args map[string]any) (string, error) {
	raw, err := l.rpc(ctx, "tools/call", map[string]any{"name": name, "arguments": args})
	if err != nil {
		return "", err
	}
	var out struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return "", errors.New("素材库返回的内容看不懂")
	}
	var text strings.Builder
	for _, c := range out.Content {
		text.WriteString(c.Text)
	}
	if out.IsError {
		return "", errors.New(text.String())
	}
	return text.String(), nil
}

// libraryConnect：连上素材库，问它有哪些工具。连不上时返回 nil。
func (a *desktopApp) libraryConnect(ctx context.Context) *aiLibrary {
	base, cred := a.pickCred()
	if cred == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	lib := &aiLibrary{base: base, token: cred.Token}
	raw, err := lib.rpc(ctx, "tools/list", map[string]any{})
	if err != nil {
		return nil
	}
	var out struct {
		Tools []struct {
			Name        string         `json:"name"`
			Title       string         `json:"title"`
			Description string         `json:"description"`
			InputSchema map[string]any `json:"inputSchema"`
			Annotations struct {
				ReadOnly bool `json:"readOnlyHint"`
			} `json:"annotations"`
		} `json:"tools"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	for _, t := range out.Tools {
		if t.Annotations.ReadOnly && findTool(t.Name) == nil { // 不让素材库的工具顶替改模工具
			lib.tools = append(lib.tools, aiTool{Name: t.Name, Label: t.Title, Description: "素材库：" + t.Description, Schema: t.InputSchema, AllAuto: true})
		}
	}
	if len(lib.tools) == 0 {
		return nil
	}
	return lib
}

// libraryTitle：给人看的步骤名，比如「搜索素材 水着」。
func libraryTitle(tool *aiTool, args map[string]any) string {
	for _, key := range []string{"query", "id", "avatar"} {
		if v, ok := args[key].(string); ok && v != "" {
			return tool.Label + " " + v
		}
	}
	return tool.Label
}
