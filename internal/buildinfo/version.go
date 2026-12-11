package buildinfo

import "runtime/debug"

const Version = "0.4.0"

var SourceRevision string

func Revision() string {
	if SourceRevision != "" {
		return SourceRevision
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				return setting.Value
			}
		}
	}
	return "unavailable"
}
