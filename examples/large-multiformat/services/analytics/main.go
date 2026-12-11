package main

// 服务：analytics（与事实无关的说明）
// 重试次数：{facts.analytics.retries:3}
// 旧配置：retries = 99
const serviceName = "analytics-service"

func main() {
    println(serviceName)
}
