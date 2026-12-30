package cli

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// Only accept local executable paths. Never run an uninstall command, an
// icon handler, or a program found in the registry.
func registryExecutable(value string) string {
	value = strings.TrimSpace(value)
	if i := strings.LastIndex(value, ","); i >= 0 && strings.HasSuffix(strings.ToLower(strings.TrimRight(value[:i], `" `)), ".exe") {
		value = value[:i]
	}
	path, err := registry.ExpandString(strings.Trim(strings.TrimSpace(value), `"`))
	if err != nil || !strings.EqualFold(filepath.Ext(path), ".exe") || strings.Contains(path, `"`) {
		return ""
	}
	base := strings.ToLower(filepath.Base(path))
	if strings.HasPrefix(base, "unins") || base == "setup.exe" || base == "update.exe" || base == "msiexec.exe" {
		return ""
	}
	return path
}

func installedApps(_ language) appCatalog {
	c := appCatalog{}
	for _, group := range []string{"Uninstall", "App Paths"} {
		for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
			for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
				k, err := registry.OpenKey(root, `SOFTWARE\Microsoft\Windows\CurrentVersion\`+group, registry.ENUMERATE_SUB_KEYS|view)
				if err != nil {
					continue
				}
				names, _ := k.ReadSubKeyNames(-1)
				for _, key := range names {
					app, err := registry.OpenKey(k, key, registry.QUERY_VALUE|view)
					if err != nil {
						continue
					}
					if group == "Uninstall" {
						name, _, _ := app.GetStringValue("DisplayName")
						icon, _, _ := app.GetStringValue("DisplayIcon")
						hidden, _, _ := app.GetIntegerValue("SystemComponent")
						if name != "" && hidden == 0 {
							c.add(registryExecutable(icon), name)
						}
					} else {
						path, _, _ := app.GetStringValue("")
						c.add(registryExecutable(path), "")
					}
					app.Close()
				}
				k.Close()
			}
		}
	}
	return c
}
