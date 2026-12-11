package camera

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// Brand 是一个品牌的 RTSP 地址模板（docs/03 §3.4）。地址中的 {host} 换成摄像头的 IP。
type Brand struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Aliases      []string `json:"aliases"`
	Main         string   `json:"main"`
	Sub          string   `json:"sub,omitempty"`
	Username     string   `json:"username,omitempty"`
	PasswordHint string   `json:"passwordHint,omitempty"`
	OnvifPort    int      `json:"onvifPort,omitempty"`
	Note         string   `json:"note,omitempty"`
}

//go:embed brands.json
var brandsJSON []byte

var brands = mustBrands()

func mustBrands() []Brand {
	var b []Brand
	if err := json.Unmarshal(brandsJSON, &b); err != nil {
		panic("camera/brands.json: " + err.Error())
	}
	return b
}

// Brands 返回内置的品牌模板。
func Brands() []Brand { return brands }

// BrandOf 按 ONVIF 返回的厂商名找品牌，找不到时返回空 ID。
func BrandOf(manufacturer string) string {
	m := strings.ToLower(strings.TrimSpace(manufacturer))
	if m == "" {
		return ""
	}
	for _, b := range brands {
		for _, a := range append([]string{b.Name}, b.Aliases...) {
			if strings.Contains(m, strings.ToLower(a)) {
				return b.ID
			}
		}
	}
	return ""
}
