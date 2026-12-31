go_library(
    name = "resp",
    srcs = [
        "facts.go",
        "invites.go",
        "keys.go",
        "layout.go",
        "lists.go",
        "org.go",
        "resp.go",
        "search.go",
        "similar.go",
        "uses.go",
        "versions.go",
    ],
    visibility = ["//cmd/punkd:all"],
    deps = [
        "///third_party/go/github.com_google_uuid//:uuid",
        "///third_party/go/github.com_redis_go-redis_v9//:v9",
        "///third_party/go/github.com_redis_go-redis_v9//maintnotifications",
        "//internal/domain",
        "//internal/store",
    ],
)

go_test(
    name = "resp_test",
    srcs = [
        "resp_integration_test.go",
        "resp_test.go",
    ],
    env = {"TEST_RESP_URL": CONFIG.TEST_RESP_URL},
    deps = [
        ":resp",
        "///third_party/go/github.com_google_uuid//:uuid",
        "///third_party/go/github.com_redis_go-redis_v9//:v9",
        "//internal/domain",
        "//internal/store",
        "//internal/store/storetest",
    ],
)
