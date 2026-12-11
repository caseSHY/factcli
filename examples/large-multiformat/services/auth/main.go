package main

// 服务：auth（与事实无关的说明）
// 重试次数：{facts.auth.retries:4}
// 旧配置：retries = 99
const serviceName = "auth-service"

func main() {
    println(serviceName)
}
