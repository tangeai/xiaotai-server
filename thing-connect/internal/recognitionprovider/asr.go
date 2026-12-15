package recognitionprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	r "thing-connect/internal/recognition"
)

var asrTaskIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

type asrResponse struct {
	RequestID string `json:"request_id"`
	Output    struct {
		ID      string `json:"task_id"`
		Status  string `json:"task_status"`
		Results []struct {
			Status string `json:"subtask_status"`
			URL    string `json:"transcription_url"`
		} `json:"results"`
	} `json:"output"`
	Usage json.RawMessage `json:"usage"`
}

func (c *Client) asrHTTPClient() *http.Client {
	if c.HTTP != nil {
		cp := *c.HTTP
		cp.Timeout = 20 * time.Second
		return &cp
	}
	return &http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (c *Client) asrRequest(ctx context.Context, method, uri, apiKey string, body io.Reader, out any, auth bool) error {
	req, err := http.NewRequestWithContext(ctx, method, uri, body)
	if err != nil {
		return r.ErrUnavailable
	}
	if auth {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	if method == http.MethodPost {
		req.Header.Set("X-DashScope-Async", "enable")
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.asrHTTPClient().Do(req)
	if err != nil {
		return r.ErrUnavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusRequestEntityTooLarge, http.StatusTooManyRequests:
		return r.ErrProviderRejected
	case http.StatusOK, http.StatusAccepted:
	default:
		return r.ErrUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil || json.Unmarshal(raw, out) != nil {
		return r.ErrUnavailable
	}
	return nil
}

// SubmitASR submits an async Bailian file transcription task pointing at a
// presigned private OSS URL.
func (c *Client) SubmitASR(ctx context.Context, cfg r.Config, model, fileURL string, diarization bool) (string, error) {
	if strings.TrimSpace(model) == "" {
		model = "qwen-audio-3.1-asr-flash-filetrans"
	}
	payload, _ := json.Marshal(map[string]any{
		"model":      model,
		"input":      map[string]any{"file_urls": []string{fileURL}},
		"parameters": map[string]bool{"diarization_enabled": diarization},
	})
	base := strings.TrimRight(cfg.ASRBaseURL, "/")
	var resp asrResponse
	if err := c.asrRequest(ctx, http.MethodPost, base+"/api/v1/services/audio/asr/transcription", cfg.EffectiveASRAPIKey(), bytes.NewReader(payload), &resp, true); err != nil {
		return "", err
	}
	if !asrTaskIDPattern.MatchString(resp.Output.ID) {
		return "", r.ErrUnavailable
	}
	return resp.Output.ID, nil
}

// PollASR polls a Bailian async file transcription task and downloads/validates
// transcript sentences from the allowlisted result URL once succeeded.
func (c *Client) PollASR(ctx context.Context, cfg r.Config, externalTaskID string) (r.ASRPollOutcome, error) {
	out := r.ASRPollOutcome{TaskID: externalTaskID, Status: "processing"}
	base := strings.TrimRight(cfg.ASRBaseURL, "/")
	var resp asrResponse
	if err := c.asrRequest(ctx, http.MethodGet, base+"/api/v1/tasks/"+externalTaskID, cfg.EffectiveASRAPIKey(), nil, &resp, true); err != nil {
		return out, err
	}
	if resp.Output.ID != externalTaskID {
		return out, r.ErrUnavailable
	}
	out.Usage = parseASRUsage(resp.Usage, resp.RequestID)
	switch resp.Output.Status {
	case "PENDING", "RUNNING":
		return out, nil
	case "FAILED", "CANCELED":
		out.Status = "failed"
		return out, nil
	case "SUCCEEDED":
	default:
		out.Status = "unknown"
		return out, nil
	}
	if len(resp.Output.Results) != 1 || resp.Output.Results[0].Status != "SUCCEEDED" {
		out.Status = "failed"
		return out, nil
	}
	link := resp.Output.Results[0].URL
	u, err := url.Parse(link)
	if err != nil || u.User != nil || u.Host == "" {
		return out, r.ErrUnavailable
	}
	allowed := (u.Scheme == "https" && strings.HasSuffix(strings.ToLower(u.Hostname()), ".aliyuncs.com")) ||
		(strings.HasPrefix(base, "http://127.0.0.1:") && strings.HasPrefix(link, base+"/"))
	if !allowed {
		return out, r.ErrUnavailable
	}
	var data struct {
		Transcripts []struct {
			Sentences []struct {
				Start   *int64 `json:"begin_time"`
				End     *int64 `json:"end_time"`
				Speaker *int   `json:"speaker_id"`
				Text    string `json:"text"`
			} `json:"sentences"`
		} `json:"transcripts"`
	}
	if err := c.asrRequest(ctx, http.MethodGet, link, "", nil, &data, false); err != nil {
		return out, err
	}
	if len(data.Transcripts) != 1 || data.Transcripts[0].Sentences == nil || len(data.Transcripts[0].Sentences) > 10000 {
		out.Status = "failed"
		return out, nil
	}
	total := 0
	for i, line := range data.Transcripts[0].Sentences {
		total += len(line.Text)
		if total > 1<<20 || line.Start == nil || line.End == nil || *line.Start < 0 || *line.End < *line.Start || len(line.Text) > 60000 {
			out.Status = "failed"
			out.Segments = nil
			return out, nil
		}
		out.Segments = append(out.Segments, r.TranscriptSegment{
			Seq:       i + 1,
			SpeakerID: line.Speaker,
			StartMS:   *line.Start,
			EndMS:     *line.End,
			Content:   line.Text,
		})
	}
	out.Status = "succeeded"
	return out, nil
}

func parseASRUsage(raw json.RawMessage, requestID string) r.CallUsage {
	u := usage(raw, requestID)
	var v struct {
		Seconds  *int64 `json:"seconds"`
		Duration *int64 `json:"duration"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &v) == nil {
		if v.Seconds != nil {
			u.AudioSeconds = v.Seconds
		} else if v.Duration != nil {
			u.AudioSeconds = v.Duration
		}
	}
	return u
}
