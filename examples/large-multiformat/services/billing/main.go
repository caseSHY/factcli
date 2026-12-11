package main

// 服务：billing（与事实无关的说明）
// 重试次数：{facts.billing.retries:5}
// 旧配置：retries = 99
const serviceName = "billing-service"

func main() {
    println(serviceName)
}
