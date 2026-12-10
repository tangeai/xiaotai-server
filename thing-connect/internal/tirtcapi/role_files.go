package tirtcapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"thing-connect/internal/ai/rolefiles"
)

// ListDevicePluginNames projects the current application's directory to
// display metadata. The caller authorizes each binding before using it.
func (c *AgentAPIClient) ListDevicePluginNames(ctx context.Context) (map[string]string, error) {
	items, err := c.ListDevicePlugins(ctx)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(items))
	for _, item := range items {
		if item.AppID == "" || item.AppID == c.cfg.AppID {
			names[item.ID] = item.Name
		}
	}
	return names, nil
}

// ReadRoleFileRecord preserves cloud JSON values that the editor's compact
// DTOs omit. It runs only after authorization in the role file workflow.
func (c *AgentAPIClient) ReadRoleFileRecord(ctx context.Context, kind rolefiles.Kind, id string) (json.RawMessage, error) {
	var path string
	switch kind {
	case rolefiles.Role:
		path = rolesPath
	case rolefiles.MCP:
		path = appMCPToolsPath
	case rolefiles.Global:
		path = mcpToolsPath
	case rolefiles.Plugin:
		path = devicePluginsPath
	case rolefiles.Knowledge:
		path = knowledgeIndexesPath
	default:
		return nil, errors.New("unknown role file resource")
	}
	path += "/" + id
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.cfg.BaseURL, "/")+path, nil)
	if err != nil {
		return nil, rolefiles.ErrUnavailable
	}
	c.signRequest(req, http.MethodGet, path, "", nil)
	res, err := c.client.Do(req)
	if err != nil {
		return nil, rolefiles.ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, nil //nolint:nilnil // The cloud confirmed absence.
	}
	var envelope roleResp
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&envelope) != nil {
		return nil, fmt.Errorf("%w: resource response status %d", rolefiles.ErrUnavailable, res.StatusCode)
	}
	if envelope.Code == http.StatusNotFound {
		return nil, nil //nolint:nilnil // The cloud confirmed absence.
	}
	if envelope.Code != http.StatusOK {
		return nil, fmt.Errorf("%w: resource response code %d", rolefiles.ErrUnavailable, envelope.Code)
	}
	if string(envelope.Data) == "null" {
		return nil, nil //nolint:nilnil // Null data is the cloud's missing-resource contract.
	}
	if kind == rolefiles.MCP || kind == rolefiles.Plugin {
		var scope struct {
			AppID json.RawMessage `json:"app_id"`
		}
		if err := json.Unmarshal(envelope.Data, &scope); err != nil {
			return nil, rolefiles.ErrUnavailable
		}
		appID := strings.Trim(string(scope.AppID), "\"")
		// Some application-scoped responses omit app_id. The request is
		// signed for this app. Honor any explicit app binding in the response.
		if appID != "" && appID != "null" && appID != c.cfg.AppID {
			return nil, nil //nolint:nilnil // This resource is outside the current application.
		}
	}
	return envelope.Data, nil
}

func (c *AgentAPIClient) CreateRoleFromFile(ctx context.Context, body json.RawMessage) (string, error) {
	role, err := c.postRole(ctx, rolesPath, body)
	var upstream *HTTPError
	switch {
	case errors.As(err, &upstream) && upstream.Rejected():
		return "", rolefiles.ErrRejected
	case err != nil:
		return "", rolefiles.ErrCreateUnconfirmed
	case role.ID == "":
		return "", fmt.Errorf("%w: cloud did not return the created role ID", rolefiles.ErrCreateUnconfirmed)
	default:
		return role.ID, nil
	}
}

func (c *AgentAPIClient) RemoveRoleFromFile(ctx context.Context, id string) error {
	err := c.doDelete(ctx, rolesPath+"/"+id)
	if err != nil && !errors.Is(err, ErrRoleNotFound) {
		return rolefiles.ErrUnavailable
	}
	return nil
}

func (c *AgentAPIClient) UpdateRoleFromFile(ctx context.Context, id string, body json.RawMessage) (json.RawMessage, error) {
	if _, err := c.putRole(ctx, rolesPath+"/"+id, body); err != nil {
		var httpErr *HTTPError
		var putErr *rolePutError
		if errors.As(err, &httpErr) && httpErr.Rejected() ||
			errors.As(err, &putErr) && (putErr.code == http.StatusBadRequest || putErr.code == http.StatusUnprocessableEntity) {
			return nil, rolefiles.ErrRejected
		}
		return nil, rolefiles.ErrUpdateUnconfirmed
	}
	record, err := c.ReadRoleFileRecord(ctx, rolefiles.Role, id)
	if err != nil || len(record) == 0 {
		return json.RawMessage("null"), nil
	}
	var role Role
	decoder := json.NewDecoder(bytes.NewReader(record))
	decoder.UseNumber()
	if err := decoder.Decode(&role); err != nil {
		return json.RawMessage("null"), nil
	}
	role.ID = id
	return json.Marshal(role)
}
