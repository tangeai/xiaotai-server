package dynamicconfig

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const eventChannel = "thingconnect:admin:config-events"

var errConfigNotFound = errors.New("admin config not registered")

var errAdminTransport = errors.New("admin config transport unavailable")

type refreshSource int

const (
	startup refreshSource = iota
	notification
	periodic
)

type Snapshot struct {
	Value    json.RawMessage `json:"value"`
	Secrets  json.RawMessage `json:"secrets"`
	Revision int64           `json:"revision"`
}

type apiResponse struct {
	Code int      `json:"code"`
	Msg  string   `json:"msg"`
	Data Snapshot `json:"data"`
}

type Ref struct {
	// KeepOnPollFailure may retain an enforcing policy during runtime
	// refresh transport failures. Invalid snapshots still invoke OnUnavailable.
	KeepOnPollFailure func() bool
	Namespace         string
	Key               string
	Reload            string
	Fallback          json.RawMessage // Default when the current Admin version has no definition.
	Apply             func(Snapshot) error
	OnUnavailable     func() // Optional fail-closed state that permits serving unrelated requests.
}

type Client struct {
	baseURL string
	key     string
	http    *http.Client
	redis   *redis.Client
	mu      sync.RWMutex
	applied map[string]int64
}

func New(serverURL, internalKey string, redisClient *redis.Client) (*Client, error) {
	serverURL = strings.TrimRight(strings.TrimSpace(serverURL), "/")
	if serverURL == "" {
		return nil, errors.New("admin.server_url is empty")
	}
	parsed, err := url.Parse(serverURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return nil, errors.New("admin.server_url must be an HTTP(S) URL without userinfo")
	}
	if len(internalKey) < 32 {
		return nil, errors.New("internal.key must be at least 32 characters")
	}
	return &Client{baseURL: serverURL, key: internalKey, http: &http.Client{Timeout: 5 * time.Second}, redis: redisClient, applied: map[string]int64{}}, nil
}

func (c *Client) Load(ctx context.Context, namespace, key string) (Snapshot, error) {
	endpoint := c.baseURL + "/v1/internal/configs/" + url.PathEscape(namespace) + "/" + url.PathEscape(key) + "?scope_type=global"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Snapshot{}, err
	}
	request.Header.Set("X-Internal-Key", c.key)
	response, err := c.http.Do(request)
	if err != nil {
		return Snapshot{}, fmt.Errorf("%w: %w", errAdminTransport, err)
	}
	defer response.Body.Close()
	if response.StatusCode >= 500 && response.StatusCode < 600 {
		return Snapshot{}, fmt.Errorf("%w: HTTP %d", errAdminTransport, response.StatusCode)
	}
	if response.StatusCode != http.StatusOK {
		if response.StatusCode == http.StatusNotFound {
			return Snapshot{}, errConfigNotFound
		}
		return Snapshot{}, fmt.Errorf("admin config returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 1024*1024))
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return Snapshot{}, fmt.Errorf("%w: %w", errAdminTransport, err)
		}
		return Snapshot{}, err
	}
	var envelope apiResponse
	if err := json.Unmarshal(body, &envelope); err != nil || envelope.Code != 200 {
		return Snapshot{}, errors.New("admin config returned an invalid response")
	}
	return envelope.Data, nil
}

func (c *Client) Run(ctx context.Context, refs []Ref) {
	byID := make(map[string]Ref, len(refs))
	runtimeRefs := make([]Ref, 0, len(refs))
	for _, ref := range refs {
		if ref.Reload == "restart" {
			continue
		}
		byID[ref.Namespace+"/"+ref.Key] = ref
		runtimeRefs = append(runtimeRefs, ref)
		_ = c.apply(ctx, ref, startup)
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	pubsub := c.redis.Subscribe(ctx, eventChannel)
	defer func() { _ = pubsub.Close() }()
	channel := pubsub.Channel(redis.WithChannelSize(100))
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.Poll(ctx, runtimeRefs)
		case message, ok := <-channel:
			if !ok {
				return
			}
			var event struct {
				Namespace string `json:"namespace"`
				ConfigKey string `json:"config_key"`
				Revision  int64  `json:"revision"`
			}
			if json.Unmarshal([]byte(message.Payload), &event) == nil {
				if ref, exists := byID[event.Namespace+"/"+event.ConfigKey]; exists {
					_ = c.apply(ctx, ref, notification)
				}
			}
		}
	}
}

// ApplyInitial loads every registered value before a service starts serving
// requests. This prevents a missing or slow Admin connection from silently
// falling back to similarly named values in config.yaml.
func (c *Client) ApplyInitial(ctx context.Context, refs []Ref) error {
	for _, ref := range refs {
		if err := c.apply(ctx, ref, startup); err != nil && ref.OnUnavailable == nil {
			return fmt.Errorf("load initial config %s/%s: %w", ref.Namespace, ref.Key, err)
		}
	}
	return nil
}

// Poll refreshes runtime references once between config notifications.
func (c *Client) Poll(ctx context.Context, refs []Ref) {
	for _, ref := range refs {
		_ = c.apply(ctx, ref, periodic)
	}
}

func (c *Client) apply(ctx context.Context, ref Ref, source refreshSource) (result error) {
	if ref.OnUnavailable != nil {
		defer func() {
			if result != nil {
				ref.OnUnavailable()
				c.mu.Lock()
				delete(c.applied, ref.Namespace+"/"+ref.Key)
				c.mu.Unlock()
				slog.WarnContext(ctx, "dynamic config unavailable", "namespace", ref.Namespace, "config_key", ref.Key)
			}
		}()
	}
	snapshot, err := c.Load(ctx, ref.Namespace, ref.Key)
	if errors.Is(err, errConfigNotFound) && len(ref.Fallback) > 0 {
		snapshot, err = Snapshot{Value: ref.Fallback}, nil
	}
	if err != nil {
		if source != startup && errors.Is(err, errAdminTransport) && ref.KeepOnPollFailure != nil && ref.KeepOnPollFailure() {
			slog.WarnContext(ctx, "dynamic config refresh failed, retaining active policy", "namespace", ref.Namespace, "config_key", ref.Key)
			return nil
		}
		if source != startup && ref.OnUnavailable == nil {
			slog.WarnContext(ctx, "reload dynamic config failed", "namespace", ref.Namespace, "config_key", ref.Key, "err", err)
		}
		return err
	}
	id := ref.Namespace + "/" + ref.Key
	c.mu.RLock()
	current, applied := c.applied[id]
	c.mu.RUnlock()
	if ref.OnUnavailable != nil && (len(snapshot.Value) == 0 || string(snapshot.Value) == "null") {
		return errors.New("missing dynamic configuration")
	}
	// A fail-closed policy must validate even a same-revision payload.
	if applied && (snapshot.Revision < current || snapshot.Revision == current && ref.OnUnavailable == nil) {
		return nil
	}
	if err := ref.Apply(snapshot); err != nil {
		if ref.OnUnavailable == nil {
			slog.ErrorContext(ctx, "apply dynamic config failed", "namespace", ref.Namespace, "config_key", ref.Key, "revision", snapshot.Revision, "err", err)
		}
		return err
	}
	c.mu.Lock()
	c.applied[id] = snapshot.Revision
	c.mu.Unlock()
	return nil
}

func (c *Client) Revisions() map[string]int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	result := make(map[string]int64, len(c.applied))
	for key, revision := range c.applied {
		result[key] = revision
	}
	return result
}
