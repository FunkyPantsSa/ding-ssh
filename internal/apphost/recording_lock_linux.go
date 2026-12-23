package apphost

import (
	"context"
	"os"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func watchNativeRecordingLock(_ *App, signal func(bool)) func() {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		bus, err := dbus.ConnectSystemBus(dbus.WithContext(ctx))
		if err != nil {
			return
		}
		defer bus.Close()
		const manager = "org.freedesktop.login1"
		const session = "org.freedesktop.login1.Session"
		callCtx, stop := context.WithTimeout(ctx, 2*time.Second)
		defer stop()
		var path dbus.ObjectPath
		if err := bus.Object(manager, "/org/freedesktop/login1").
			CallWithContext(callCtx, manager+".Manager.GetSessionByPID", 0, uint32(os.Getpid())).Store(&path); err != nil {
			return
		}
		events := make(chan *dbus.Signal, 16)
		bus.Signal(events)
		defer bus.RemoveSignal(events)
		for _, iface := range []string{session, "org.freedesktop.DBus.Properties"} {
			err := bus.AddMatchSignalContext(callCtx, dbus.WithMatchSender(manager),
				dbus.WithMatchObjectPath(path), dbus.WithMatchInterface(iface))
			if err != nil {
				return
			}
		}
		var current dbus.Variant
		if err := bus.Object(manager, path).CallWithContext(callCtx, "org.freedesktop.DBus.Properties.Get", 0, session, "LockedHint").Store(&current); err == nil {
			if locked, ok := current.Value().(bool); ok {
				signal(locked)
			}
		}
		for {
			select {
			case <-ctx.Done():
				return
			case event, ok := <-events:
				if !ok {
					return
				}
				switch event.Name {
				case session + ".Lock":
					signal(true)
				case session + ".Unlock":
					// The desktop's LockedHint clears once its unlock completes.
				case "org.freedesktop.DBus.Properties.PropertiesChanged":
					if len(event.Body) < 2 || event.Body[0] != session {
						continue
					}
					if properties, ok := event.Body[1].(map[string]dbus.Variant); ok {
						if locked, ok := properties["LockedHint"].Value().(bool); ok {
							signal(locked)
						}
					}
				}
			}
		}
	}()
	return cancel
}

func WithRecordingWindowsOptions(_ *App, options application.WindowsOptions) application.WindowsOptions {
	return options
}
