package naming

import (
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// sbsRe matches SBS / HSBS / side-by-side / 3dh style stereoscopic markers
	// (not part of a longer word).
	sbsRe = regexp.MustCompile(`(?i)(^|[^a-z])(sbs|hsbs|side[-_ ]?by[-_ ]?side|3dh)([^a-z]|$)`)
	// tbRe matches TB / HTB / top-bottom / OU stereo markers.
	tbRe = regexp.MustCompile(`(?i)(^|[^a-z])(tb|htb|top[-_ ]?bottom|ou)([^a-z]|$)`)
	// 180/360 need a standalone token: FC2-PPV-2360552 or FC2-1807912 must not
	// count as VR markers.
	deg180Re = regexp.MustCompile(`(^|[^0-9a-z])180([^0-9a-z]|$)`)
	deg360Re = regexp.MustCompile(`(^|[^0-9a-z])360([^0-9a-z]|$)`)
)

// DetectProjection infers the VR projection from a file name. It only returns
// a value when the name carries an explicit marker; unknown stays "" so the
// caller keeps the stored (default flat / manual) value.
func DetectProjection(name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if sbsRe.MatchString(base) {
		return "stereo_sbs"
	}
	if tbRe.MatchString(base) {
		return "stereo_tb"
	}
	if deg360Re.MatchString(base) {
		return "equirect360"
	}
	if deg180Re.MatchString(base) {
		return "equirect180"
	}
	return ""
}
