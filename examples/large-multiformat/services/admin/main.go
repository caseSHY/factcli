package main

// 服务：admin（与事实无关的说明）
// 重试次数：{facts.admin.retries:4}
// 旧配置：retries = 99
const serviceName = "admin-service"

func main() {
    println(serviceName)
}
