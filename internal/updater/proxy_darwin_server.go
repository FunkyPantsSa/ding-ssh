//go:build darwin && (!cgo || server)

package updater

import "net/url"

func systemProxy() (*url.URL, error) { return nil, nil }
