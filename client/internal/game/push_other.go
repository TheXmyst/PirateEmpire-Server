//go:build !android

package game

// Notifications : seulement dans l'appli Android (voir push_android.go).

func pushPlatformSupported() bool                    { return false }
func pushInit(apiKey, appID, project, sender string) {}
func pushToken() string                              { return "" }
func notificationsAllowed() bool                     { return false }
func requestNotificationPermission()                 {}
