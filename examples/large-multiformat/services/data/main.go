package main

// 服务：data（与事实无关的说明）
// 重试次数：{facts.data.retries:3}
// 旧配置：retries = 99
const serviceName = "data-service"

func main() {
    println(serviceName)
}
