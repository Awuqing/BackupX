package service

import (
	"encoding/json"
	"errors"
	"strings"

	"backupx/server/internal/model"
)

const privateCommandPrefix = "command:v1:"

// 入队时连同节点和命令类型一起加密，给 Agent 的报文保持原格式。
type privateCommandPayload struct {
	NodeID uint            `json:"nodeId"`
	Type   string          `json:"type"`
	Body   json.RawMessage `json:"body"`
}

func (s *AgentService) protectCommand(cmd *model.AgentCommand, body json.RawMessage) error {
	if !cmd.HasPrivatePayload() {
		cmd.Payload = string(body)
		return nil
	}
	if s.cipher == nil {
		return errors.New("agent command encryption is unavailable")
	}
	value, err := s.cipher.EncryptJSON(privateCommandPayload{NodeID: cmd.NodeID, Type: cmd.Type, Body: body})
	if err != nil {
		return errors.New("cannot encrypt agent command")
	}
	cmd.Payload = privateCommandPrefix + value
	return nil
}

func (s *AgentService) readCommand(cmd *model.AgentCommand) (json.RawMessage, error) {
	value, encrypted := strings.CutPrefix(cmd.Payload, privateCommandPrefix)
	if !encrypted {
		// 兼容升级时尚未被领取的 JSON 参数。仓库已在领取事务中清空私密参数。
		if cmd.HasPrivatePayload() && (!strings.HasPrefix(strings.TrimSpace(value), "{") || !json.Valid([]byte(value))) {
			return nil, errors.New("invalid agent command payload")
		}
		return json.RawMessage(value), nil
	}
	if !cmd.HasPrivatePayload() || s.cipher == nil {
		return nil, errors.New("agent command decryption is unavailable")
	}
	var decoded privateCommandPayload
	if err := s.cipher.DecryptJSON(value, &decoded); err != nil || decoded.NodeID != cmd.NodeID || decoded.Type != cmd.Type || len(decoded.Body) == 0 {
		return nil, errors.New("cannot read protected agent command")
	}
	return decoded.Body, nil
}
