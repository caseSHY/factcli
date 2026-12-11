package main

// 服务：notify（与事实无关的说明）
// 重试次数：{facts.notify.retries:2}
// 旧配置：retries = 99
const serviceName = "notify-service"

func main() {
    println(serviceName)
}
