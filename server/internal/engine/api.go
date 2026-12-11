package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"easyeye/internal/mtx"
)

// apiClient 调用 MediaMTX 控制 API，使用服务端凭据（docs/03 §2.3）。
type apiClient struct {
	base string
	cred mtx.Credential
	http *http.Client
}

func newAPIClient(port int, cred mtx.Credential) *apiClient {
	return &apiClient{base: fmt.Sprintf("http://127.0.0.1:%d", port), cred: cred, http: &http.Client{Timeout: 5 * time.Second}}
}

func (a *apiClient) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, body)
	if err != nil {
		return err
	}
	req.SetBasicAuth(a.cred.User, a.cred.Pass)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("mediamtx %s %s: HTTP %d %s", method, path, resp.StatusCode, bytes.TrimSpace(msg))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// pathConf 是控制 API 返回的路径配置中我们关心的字段。
type pathConf struct {
	Name          string `json:"name"`
	Source        string `json:"source"`
	RTSPTransport string `json:"rtspTransport"`
	Record        bool   `json:"record"`
}

func (a *apiClient) configPaths(ctx context.Context) (map[string]pathConf, error) {
	var body struct {
		Items []pathConf `json:"items"`
	}
	if err := a.do(ctx, http.MethodGet, "/v3/config/paths/list?itemsPerPage=10000", nil, &body); err != nil {
		return nil, err
	}
	out := make(map[string]pathConf, len(body.Items))
	for _, p := range body.Items {
		out[p.Name] = p
	}
	return out, nil
}

// apiPath 是写入控制 API 的路径配置。publisher 路径不写 rtspTransport。
type apiPath struct {
	Source        string `json:"source"`
	RTSPTransport string `json:"rtspTransport,omitempty"`
	Record        bool   `json:"record"`
}

func toAPIPath(p mtx.Path) apiPath {
	return apiPath{Source: p.Source, RTSPTransport: p.RTSPTransport, Record: p.Record != nil && *p.Record}
}

func (a *apiClient) addPath(ctx context.Context, name string, p mtx.Path) error {
	return a.do(ctx, http.MethodPost, "/v3/config/paths/add/"+url.PathEscape(name), toAPIPath(p), nil)
}

// replacePath 整体替换路径配置。修改拉流地址时 MediaMTX 会重建该路径的连接。
func (a *apiClient) replacePath(ctx context.Context, name string, p mtx.Path) error {
	return a.do(ctx, http.MethodPost, "/v3/config/paths/replace/"+url.PathEscape(name), toAPIPath(p), nil)
}

func (a *apiClient) deletePath(ctx context.Context, name string) error {
	return a.do(ctx, http.MethodDelete, "/v3/config/paths/delete/"+url.PathEscape(name), nil, nil)
}

// pathStatus 是 /v3/paths/list 中我们关心的字段（v1.22.1）。
type pathStatus struct {
	Name string `json:"name"`
	// Online 表示已经拉到流，取 MediaMTX 的 available。不能用 MediaMTX 的 online：
	// 配置了拉流地址的路径，拉流失败时 online 也一直是 true（MediaMTX internal/core/path.go 的 isOnline）
	Online       bool   `json:"available"`
	Recording    bool   `json:"recording"`
	InboundBytes uint64 `json:"inboundBytes"`
	ReaderCount  int    `json:"readerCount"`
	Tracks       []struct {
		Codec string `json:"codec"`
	} `json:"tracks2"`
}

func (a *apiClient) paths(ctx context.Context) ([]pathStatus, error) {
	var body struct {
		Items []pathStatus `json:"items"`
	}
	if err := a.do(ctx, http.MethodGet, "/v3/paths/list?itemsPerPage=10000", nil, &body); err != nil {
		return nil, err
	}
	return body.Items, nil
}

// ping 用于健康检查和启动时等待控制 API 就绪。
func (a *apiClient) ping(ctx context.Context) error {
	return a.do(ctx, http.MethodGet, "/v3/config/global/get", nil, nil)
}
