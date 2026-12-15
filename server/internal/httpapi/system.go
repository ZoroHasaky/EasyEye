package httpapi

import (
	"context"
	"errors"
	"sync"
	"time"

	"easyeye/internal/apierr"
	"easyeye/internal/authz"
	"easyeye/internal/recording"
	"easyeye/internal/sysinfo"
	"easyeye/internal/version"
)

// StorageManager 是存储管理（*recording.Storage）提供给接口的部分。测试中可以为空。
type StorageManager interface {
	Paused() bool
	Alert() recording.Alert
	Usage(ctx context.Context) (map[int64]recording.Usage, error)
	Threshold() uint64
	SetThreshold(ctx context.Context, bytes uint64) error
	Limit() uint64
	SetLimit(ctx context.Context, bytes uint64) error
	// 手动删除录像（docs/03 §6.5）
	DeleteFiles(ctx context.Context, cameraID int64, ids []int64) (recording.Deleted, error)
	ClearCameras(ctx context.Context, cameraIDs []int64, deletedCameras bool) (recording.Deleted, error)
	PurgeDeleted(ctx context.Context) (recording.Deleted, error)
}

// cpuSampler 每 5 秒采样一次 CPU 使用率，接口直接返回最近一次的值。
type cpuSampler struct {
	once sync.Once
	mu   sync.Mutex
	pct  float64
	ok   bool
	cpu  sysinfo.CPU
}

func (c *cpuSampler) start() {
	c.once.Do(func() {
		c.cpu.Percent()
		go func() {
			for range time.Tick(5 * time.Second) {
				p, ok := c.cpu.Percent()
				c.mu.Lock()
				c.pct, c.ok = p, ok
				c.mu.Unlock()
			}
		}()
	})
}

func (c *cpuSampler) get() (float64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pct, c.ok
}

var startedAt = time.Now()

func (s *Server) GetSystemStatus(ctx context.Context, _ GetSystemStatusRequestObject) (GetSystemStatusResponseObject, error) {
	u := principal(ctx).User
	admin := authz.IsAdmin(u)
	out := SystemStatus{
		Version: version.Version, UptimeSeconds: int64(time.Since(startedAt).Seconds()),
		MediaEngine: Unavailable, Cameras: []CameraSystemStatus{},
	}
	if s.engine != nil && s.engine.Healthy(ctx) == nil {
		out.MediaEngine = Ok
	}
	tz, _, err := s.homeTimezone(ctx)
	if err != nil {
		return nil, err
	}
	out.Timezone = tz
	s.cpu.start()
	if p, ok := s.cpu.get(); ok {
		out.CpuPercent = &p
	}
	if total, avail, ok := sysinfo.Memory(); ok {
		out.Memory = &MemoryUsage{TotalBytes: int64(total), AvailableBytes: int64(avail)} //nolint:gosec // 内存不会超过 int64
	}

	var usage map[int64]recording.Usage
	if s.storage != nil {
		out.RecordingPaused = s.storage.Paused()
		if a := s.storage.Alert(); a.Level != "" {
			sa := &StorageAlert{Level: StorageAlertLevel(a.Level), At: a.At}
			if !a.DeletedBefore.IsZero() {
				sa.DeletedBefore = &a.DeletedBefore
			}
			out.Alert = sa
		}
		if admin {
			var err error
			if usage, err = s.storage.Usage(ctx); err != nil {
				return nil, err
			}
		}
	}

	cams, err := s.cameras.List(ctx)
	if err != nil {
		return nil, err
	}
	var totalUsed, camerasUsed int64 // 所有录像、现有摄像头的录像（差值是已删除的摄像头留下的）
	var totalKbps int
	for _, u := range usage {
		totalUsed += u.Bytes
	}
	limits := map[int64]int64{} // 摄像头自己的录像容量上限
	for _, c := range cams {
		camerasUsed += usage[c.ID].Bytes
		if c.RecordingsLimitBytes > 0 {
			limits[c.ID] = c.RecordingsLimitBytes
		}
		if !s.authz.Can(u, authz.View, c.ID) {
			continue
		}
		cs := CameraSystemStatus{Id: c.ID, Name: c.Name, Enabled: c.Enabled == 1}
		if s.engine != nil {
			if st, ok := s.engine.CameraStatus(c.ID); ok {
				cs.Status = CameraStatus{Online: st.Online, SubOnline: st.SubOnline, Recording: st.Recording,
					BitrateKbps: st.BitrateKbps, Viewers: st.Viewers}
			}
		}
		if us, ok := usage[c.ID]; ok {
			cs.RecordingsBytes, cs.OldestRecording, cs.AverageBitrateKbps = &us.Bytes, &us.Oldest, &us.BitrateKbps
			if c.Enabled == 1 && c.RecordEnabled == 1 {
				totalKbps += us.BitrateKbps
			}
		}
		out.Cameras = append(out.Cameras, cs)
	}

	if admin {
		if total, free, err := sysinfo.DiskSpace(s.recordingsDir); err == nil {
			var set, limit uint64
			if s.storage != nil {
				set, limit = s.storage.Threshold(), s.storage.Limit()
			}
			low, _ := recording.Thresholds(total, set)
			deleted := totalUsed - camerasUsed
			out.Storage = &StorageStatus{Dir: s.recordingsDir, TotalBytes: int64(total), FreeBytes: int64(free), //nolint:gosec // 磁盘容量不会超过 int64
				RecordingsBytes: totalUsed, ThresholdBytes: int64(low), DeletedCamerasBytes: &deleted} //nolint:gosec // 同上
			if limit > 0 {
				v := int64(limit) //nolint:gosec // 设置时已限制范围
				out.Storage.LimitBytes = &v
			}
			// 录像可用的空间 = 已用 + 可用 - 阈值，不超过录像合计的上限；按所有录像摄像头的码率之和估算天数。
			// 摄像头有自己的上限时，再按它自己的码率算一次，取较短的（docs/03 §6.3、§6.4）
			if totalKbps > 0 {
				avail := max(0, float64(totalUsed)+float64(free)-float64(low))
				if limit > 0 {
					avail = min(avail, float64(limit))
				}
				days := avail / bytesPerDay(totalKbps)
				for i := range out.Cameras {
					c := &out.Cameras[i]
					if c.AverageBitrateKbps == nil {
						continue
					}
					d := days
					if l, ok := limits[c.Id]; ok && *c.AverageBitrateKbps > 0 {
						d = min(d, float64(l)/bytesPerDay(*c.AverageBitrateKbps))
					}
					c.EstimatedDays = &d
				}
			}
		}
	}
	return GetSystemStatus200JSONResponse(out), nil
}

// bytesPerDay 是码率为 kbps 时一天录像的字节数。
func bytesPerDay(kbps int) float64 { return float64(kbps) * 1000 / 8 * 86400 }

// GetStorageSettings 返回录像存储的设置（docs/03 §6.2）。
func (s *Server) GetStorageSettings(ctx context.Context, _ GetStorageSettingsRequestObject) (GetStorageSettingsResponseObject, error) {
	total, _, err := sysinfo.DiskSpace(s.recordingsDir)
	if err != nil {
		return nil, apierr.Internal(err)
	}
	return GetStorageSettings200JSONResponse(s.storageSettings(total)), nil
}

func (s *Server) storageSettings(total uint64) StorageSettings {
	var set, limit uint64
	if s.storage != nil {
		set, limit = s.storage.Threshold(), s.storage.Limit()
	}
	auto, _ := recording.Thresholds(total, 0)
	eff, _ := recording.Thresholds(total, set)
	out := StorageSettings{
		AutoThresholdBytes: int64(auto), EffectiveThresholdBytes: int64(eff), //nolint:gosec // 磁盘容量不会超过 int64
		MinThresholdBytes: recording.MinThreshold, MaxThresholdBytes: int64(total / 2), //nolint:gosec // 同上
		MinLimitBytes: recording.MinLimit, MaxLimitBytes: int64(total), //nolint:gosec // 同上
	}
	if set > 0 {
		v := int64(set) //nolint:gosec // 设置时已限制范围
		out.ThresholdBytes = &v
	}
	if limit > 0 {
		v := int64(limit) //nolint:gosec // 同上
		out.LimitBytes = &v
	}
	return out
}

// UpdateStorageSettings 修改水位阈值和录像合计的容量上限。thresholdBytes 为 null 时恢复自动，limitBytes 为 null 时不限制。
func (s *Server) UpdateStorageSettings(ctx context.Context, req UpdateStorageSettingsRequestObject) (UpdateStorageSettingsResponseObject, error) {
	if s.storage == nil {
		return nil, apierr.Internal(errors.New("storage manager not configured"))
	}
	total, _, err := sysinfo.DiskSpace(s.recordingsDir)
	if err != nil {
		return nil, apierr.Internal(err)
	}
	var v uint64
	if t := req.Body.ThresholdBytes; t != nil {
		if *t < recording.MinThreshold || uint64(*t) > total/2 {
			return nil, apierr.BadRequest("thresholdBytes out of range").WithDetails(map[string]any{
				"field": "thresholdBytes", "min": recording.MinThreshold, "max": total / 2,
			})
		}
		v = uint64(*t)
	}
	var limit uint64
	if l := req.Body.LimitBytes; l != nil {
		if *l < recording.MinLimit || uint64(*l) > total {
			return nil, apierr.BadRequest("limitBytes out of range").WithDetails(map[string]any{
				"field": "limitBytes", "min": recording.MinLimit, "max": total,
			})
		}
		limit = uint64(*l)
	}
	// 先保存上限：两次检查中，第二次按新的阈值和上限
	if err := s.storage.SetLimit(ctx, limit); err != nil {
		return nil, err
	}
	if err := s.storage.SetThreshold(ctx, v); err != nil {
		return nil, err
	}
	return UpdateStorageSettings200JSONResponse(s.storageSettings(total)), nil
}
