//go:build android

package game

import "sync"

// push_android.go : le lien avec Firebase, qui vit côté Java (MainActivity).
// Le Java démarre Firebase quand le jeu le lui demande (pushInit), puis
// donne le jeton du téléphone (AndroidPushToken) : le jeu l'envoie au serveur.

var androidPush struct {
	sync.Mutex
	token string
}

// AndroidPushToken : jeton Firebase du téléphone (appelé par le Java, à
// chaque nouveau jeton).
func AndroidPushToken(token string) {
	androidPush.Lock()
	androidPush.token = token
	androidPush.Unlock()
}

func pushPlatformSupported() bool { return androidHost != nil }

func pushInit(apiKey, appID, project, sender string) {
	if androidHost != nil {
		androidHost.InitPush(apiKey, appID, project, sender)
	}
}

func pushToken() string {
	androidPush.Lock()
	defer androidPush.Unlock()
	return androidPush.token
}

func notificationsAllowed() bool {
	return androidHost != nil && androidHost.NotificationsAllowed()
}

func requestNotificationPermission() {
	if androidHost != nil {
		androidHost.RequestNotificationPermission()
	}
}
