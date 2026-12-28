go_library(
    name = "tortoise",
    srcs = [
        "facts.go",
        "keys.go",
        "layout.go",
        "org.go",
        "search.go",
        "tortoise.go",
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
    name = "tortoise_test",
    srcs = [
        "tortoise_integration_test.go",
        "tortoise_test.go",
    ],
    env = {"TEST_TORTOISE_URL": CONFIG.TEST_TORTOISE_URL},
    deps = [
        ":tortoise",
        "///third_party/go/github.com_google_uuid//:uuid",
        "///third_party/go/github.com_redis_go-redis_v9//:v9",
        "//internal/domain",
        "//internal/store",
        "//internal/store/storetest",
    ],
)
