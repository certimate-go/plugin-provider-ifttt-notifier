package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/certimate-go/certimate/pkg/plugin"
)

type accessConfig struct {
	APIKey string `json:"apiKey"`
	Event  string `json:"event"`
}

type optionsConfig struct {
	SubjectField string `json:"subjectField"`
	MessageField string `json:"messageField"`
}

func (*server) Process(ctx context.Context, req *plugin.Request, _ *slog.Logger) (*plugin.Result, error) {
	var access accessConfig
	if req.AccessConfigJSON != "" {
		if err := json.Unmarshal([]byte(req.AccessConfigJSON), &access); err != nil {
			return nil, errors.New("invalid notification access configuration")
		}
	}
	var options optionsConfig
	if req.ExtendedConfigJSON != "" {
		if err := json.Unmarshal([]byte(req.ExtendedConfigJSON), &options); err != nil {
			return nil, errors.New("invalid notification config configuration")
		}
	}

	if strings.TrimSpace(access.APIKey) == "" {
		return nil, errors.New("apiKey is required")
	}
	if strings.TrimSpace(access.Event) == "" {
		return nil, errors.New("event is required")
	}

	if err := notify(ctx, access, options, req.Notify.Subject, req.Notify.Message); err != nil {
		return nil, err
	}
	return &plugin.Result{Notify: &plugin.NotifyResult{}}, nil
}

func notify(ctx context.Context, access accessConfig, options optionsConfig, subject, message string) error {
	subjectField, messageField := options.SubjectField, options.MessageField
	if subjectField == "" {
		subjectField = "value1"
	}
	if messageField == "" {
		messageField = "value2"
	}
	if !isEventField(subjectField) || !isEventField(messageField) || subjectField == messageField {
		return errors.New("choose two different IFTTT fields from value1, value2, and value3")
	}
	endpoint := "https://maker.ifttt.com/trigger/" + url.PathEscape(access.Event) + "/with/key/" + url.PathEscape(access.APIKey)
	response, err := sendJSON(ctx, endpoint, nil, map[string]string{subjectField: subject, messageField: message})
	if err != nil {
		return err
	}
	if !strings.Contains(string(response), "Congratulations") {
		return errors.New("IFTTT did not acknowledge the event")
	}
	return nil
}

func isEventField(value string) bool {
	return value == "value1" || value == "value2" || value == "value3"
}

func sendJSON(ctx context.Context, endpoint string, headers http.Header, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, errors.New("failed to encode notification")
	}
	return send(ctx, http.MethodPost, endpoint, "application/json", bytes.NewReader(body), headers)
}

var client = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func send(ctx context.Context, method, endpoint, contentType string, body io.Reader, headers http.Header) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, errors.New("invalid notification URL")
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}

	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("request to provider failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("provider returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil {
		return nil, errors.New("failed to read provider response")
	}
	return data, nil
}
