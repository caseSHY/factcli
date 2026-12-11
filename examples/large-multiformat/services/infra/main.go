package main

// 服务：infra（与事实无关的说明）
// 重试次数：{facts.infra.retries:2}
// 旧配置：retries = 99
const serviceName = "infra-service"

func main() {
    println(serviceName)
}
