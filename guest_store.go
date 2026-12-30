package main

import (
	"strings"
	"sync"
	"time"
)

// 访客模式：凭据保存在用户浏览器本地，随请求头带到服务端；
// 服务端只把访客资料放在进程内临时存储（guestStore）中，用于保存七天学堂 token 等临时状态，
// 不写入 data.json / 数据库，进程重启或长时间不活跃即自动清除。
const (
	guestUserPrefix = "guest_"
	guestIdleTTL    = 6 * time.Hour
	guestSweepEvery = 30 * time.Minute
)

var (
	guestStore = NewMemoryStore()
	guestMu    sync.Mutex
	guestSeen  = map[string]time.Time{}
	guestSwept time.Time
)

func isGuestUserKey(userKey string) bool {
	return strings.HasPrefix(userKey, guestUserPrefix)
}

// guestTouch 记录访客最近活跃时间，并顺带清理长时间不活跃的访客内存数据。
func guestTouch(userKey string) {
	now := time.Now()
	guestMu.Lock()
	defer guestMu.Unlock()
	guestSeen[userKey] = now
	if now.Sub(guestSwept) < guestSweepEvery {
		return
	}
	guestSwept = now
	for key, seen := range guestSeen {
		if now.Sub(seen) > guestIdleTTL {
			delete(guestSeen, key)
			guestStore.DeleteUser(key)
		}
	}
}
