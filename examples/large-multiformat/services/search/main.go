package main

// 服务：search（与事实无关的说明）
// 重试次数：{facts.search.retries:1}
// 旧配置：retries = 99
const serviceName = "search-service"

func main() {
    println(serviceName)
}
