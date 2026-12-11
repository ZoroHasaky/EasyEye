package mtx

import (
	"fmt"

	"go.yaml.in/yaml/v3"
)

// Ports 是 MediaMTX 和 easyeye-server 内部接口的端口。除 WebRTC 媒体端口外都只监听 127.0.0.1（docs/03 §2.1）。
type Ports struct {
	RTSP, HLS, WebRTC, API int
	// Internal 是 easyeye-server 给 MediaMTX 调用的内部接口（鉴权、钩子）
	Internal    int
	WebRTCMedia int // UDP 和 TCP，对外
}

// PortsFromBase 按基准值计算内部端口，默认基准 18000 对应 18554、18888、18889、19997 和 18080。
func PortsFromBase(base, webrtcMedia int) Ports {
	return Ports{RTSP: base + 554, HLS: base + 888, WebRTC: base + 889, API: base + 1997, Internal: base + 80, WebRTCMedia: webrtcMedia}
}

// LoopbackOnly 返回只监听 127.0.0.1 的端口。摄像头地址不能指向这些端口（docs/03 §3.1）。
func (p Ports) LoopbackOnly() []int {
	return []int{p.RTSP, p.HLS, p.WebRTC, p.API, p.Internal}
}

// Config 是生成的 mediamtx.yml。只列出需要显式设置的项，其余使用 MediaMTX 默认值。
type Config struct {
	LogLevel        string   `yaml:"logLevel"`
	LogDestinations []string `yaml:"logDestinations"`

	AuthMethod      string `yaml:"authMethod"`
	AuthHTTPAddress string `yaml:"authHTTPAddress"`
	AuthHTTPExclude []any  `yaml:"authHTTPExclude"`

	API        bool   `yaml:"api"`
	APIAddress string `yaml:"apiAddress"`
	Metrics    bool   `yaml:"metrics"`
	PProf      bool   `yaml:"pprof"`
	Playback   bool   `yaml:"playback"`
	RTMP       bool   `yaml:"rtmp"`
	SRT        bool   `yaml:"srt"`
	MoQ        bool   `yaml:"moq"`

	RTSP           bool     `yaml:"rtsp"`
	RTSPAddress    string   `yaml:"rtspAddress"`
	RTSPTransports []string `yaml:"rtspTransports"`

	HLS        bool   `yaml:"hls"`
	HLSAddress string `yaml:"hlsAddress"`
	HLSVariant string `yaml:"hlsVariant"`

	WebRTC                  bool   `yaml:"webrtc"`
	WebRTCAddress           string `yaml:"webrtcAddress"`
	WebRTCLocalUDPAddress   string `yaml:"webrtcLocalUDPAddress"`
	WebRTCLocalTCPAddress   string `yaml:"webrtcLocalTCPAddress"`
	WebRTCIPsFromInterfaces bool   `yaml:"webrtcIPsFromInterfaces"`
	// 只从这些网卡取 ICE 候选地址。NAS 上通常有 docker 网桥、代理软件的 TUN 网卡，它们的地址对客户端没用
	WebRTCIPsFromInterfacesList []string `yaml:"webrtcIPsFromInterfacesList,omitempty"`
	WebRTCAdditionalHosts       []string `yaml:"webrtcAdditionalHosts"`

	PathDefaults Path            `yaml:"pathDefaults"`
	Paths        map[string]Path `yaml:"paths"`
}

// Path 是单个路径的配置。
type Path struct {
	Source                     string `yaml:"source,omitempty"`
	RTSPTransport              string `yaml:"rtspTransport,omitempty"`
	Record                     *bool  `yaml:"record,omitempty"`
	RecordPath                 string `yaml:"recordPath,omitempty"`
	RecordFormat               string `yaml:"recordFormat,omitempty"`
	RecordPartDuration         string `yaml:"recordPartDuration,omitempty"`
	RecordSegmentDuration      string `yaml:"recordSegmentDuration,omitempty"`
	RecordDeleteAfter          string `yaml:"recordDeleteAfter,omitempty"`
	RunOnAvailable             string `yaml:"runOnAvailable,omitempty"`
	RunOnUnavailable           string `yaml:"runOnUnavailable,omitempty"`
	RunOnRecordSegmentCreate   string `yaml:"runOnRecordSegmentCreate,omitempty"`
	RunOnRecordSegmentComplete string `yaml:"runOnRecordSegmentComplete,omitempty"`
}

// Options 是生成配置所需的输入。
type Options struct {
	Ports          Ports
	AuthURL        string   // easyeye-server 的内部鉴权接口
	RecordingsDir  string   // 使用正斜杠
	HookCommand    string   // 钩子命令前缀，后面追加事件名
	AdditionalICE  []string // 外网访问设置中的公网 IP 或域名
	ICEInterfaces  []string // 只从这些网卡取 ICE 候选地址，为空表示全部网卡
	LogLevel       string
	SegmentMinutes int
}

// NewConfig 返回只监听本机、所有请求都走 http 鉴权的基础配置（docs/03 §2.3）。
func NewConfig(o Options) Config {
	loop := func(p int) string { return fmt.Sprintf("127.0.0.1:%d", p) }
	no := false
	if o.LogLevel == "" {
		o.LogLevel = "info"
	}
	if o.SegmentMinutes == 0 {
		o.SegmentMinutes = 15
	}
	hosts := o.AdditionalICE
	if hosts == nil {
		hosts = []string{}
	}
	return Config{
		LogLevel:        o.LogLevel,
		LogDestinations: []string{"stdout"},

		AuthMethod:      "http",
		AuthHTTPAddress: o.AuthURL,
		AuthHTTPExclude: []any{},

		API:        true,
		APIAddress: loop(o.Ports.API),

		RTSP:           true,
		RTSPAddress:    loop(o.Ports.RTSP),
		RTSPTransports: []string{"tcp"},

		HLS:        true,
		HLSAddress: loop(o.Ports.HLS),
		HLSVariant: "lowLatency",

		WebRTC:                      true,
		WebRTCAddress:               loop(o.Ports.WebRTC),
		WebRTCLocalUDPAddress:       fmt.Sprintf(":%d", o.Ports.WebRTCMedia),
		WebRTCLocalTCPAddress:       fmt.Sprintf(":%d", o.Ports.WebRTCMedia),
		WebRTCIPsFromInterfaces:     true,
		WebRTCIPsFromInterfacesList: o.ICEInterfaces,
		WebRTCAdditionalHosts:       hosts,

		PathDefaults: Path{
			Record:                     &no,
			RecordFormat:               "fmp4",
			RecordPath:                 o.RecordingsDir + "/%path/%Y-%m-%d/%H-%M-%S-%f_%z",
			RecordPartDuration:         "1s",
			RecordSegmentDuration:      fmt.Sprintf("%dm", o.SegmentMinutes),
			RecordDeleteAfter:          "0s",
			RunOnRecordSegmentCreate:   hook(o.HookCommand, "segment-create"),
			RunOnRecordSegmentComplete: hook(o.HookCommand, "segment-complete"),
			RunOnAvailable:             hook(o.HookCommand, "path-available"),
			RunOnUnavailable:           hook(o.HookCommand, "path-unavailable"),
		},
		Paths: map[string]Path{},
	}
}

// hook 返回钩子命令。HookCommand 为空时不设置钩子（测试中可执行文件是测试程序本身，不能被当作钩子运行）。
func hook(prefix, event string) string {
	if prefix == "" {
		return ""
	}
	return prefix + " " + event
}

// Marshal 序列化为 YAML。不拼接字符串，避免注入（docs/04 §2）。
func (c Config) Marshal() ([]byte, error) {
	return yaml.Marshal(c)
}
