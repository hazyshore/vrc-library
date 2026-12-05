package main

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// The desktop launcher owns both ends of this private child-process channel.
// Recovery is deliberately not a route on the library's HTTP listeners.
func (s *accountStore) serveLocalRecovery(in io.Reader, out io.Writer) {
	reader, writer := json.NewDecoder(in), json.NewEncoder(out)
	for {
		var req struct{ Action, Name, Password string }
		if reader.Decode(&req) != nil {
			return
		}
		var reply struct {
			Names []string `json:"names,omitempty"`
			Error string   `json:"error,omitempty"`
		}
		s.mu.Lock()
		switch req.Action {
		case "list":
			for _, a := range s.Accounts {
				if a.Role == roleAdmin && !a.Disabled {
					reply.Names = append(reply.Names, a.Name)
				}
			}
		case "reset":
			if err := s.recoverLocalAdminLocked(req.Name, req.Password); err != nil {
				reply.Error = err.Error()
			}
		default:
			reply.Error = "无效的恢复请求"
		}
		s.mu.Unlock()
		if writer.Encode(reply) != nil {
			return
		}
	}
}

func (s *accountStore) recoverLocalAdminLocked(name, password string) error {
	a := s.findLocked(name)
	if a == nil || a.Role != roleAdmin || a.Disabled {
		return errors.New("请选择已有的、已启用的本地管理员")
	}
	if err := validPassword(password); err != nil {
		return err
	}
	s.revokeLocked(a.Name)
	if err := s.saveSessionsLocked(); err != nil {
		return errors.New("旧登录状态未能清除，请检查应用数据目录的写入权限")
	}
	previous := *a
	a.setPassword(password)
	if err := s.saveLocked(); err != nil {
		*a = previous
		return errors.New("密码保存失败，请检查应用数据目录的写入权限")
	}
	user := strings.ToLower(a.Name)
	for key := range s.fails {
		if key == "g:"+user || strings.HasPrefix(key, "n:"+user+"\x00") || key == "i:127.0.0.1" || key == "i:::1" {
			delete(s.fails, key)
		}
	}
	return nil
}
