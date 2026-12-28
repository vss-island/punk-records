go_library(
    name = "store",
    srcs = [
        "store.go",
        "validate.go",
    ],
    visibility = [
        "//cmd/punkd:all",
        "//internal/service:all",
        "//internal/store/memory:all",
        "//internal/store/postgres:all",
        "//internal/store/storetest:all",
        "//internal/store/tortoise:all",
    ],
    deps = [
        "///third_party/go/github.com_google_uuid//:uuid",
        "//internal/domain",
    ],
)

go_test(
    name = "store_test",
    srcs = ["store_test.go"],
    deps = [
        ":store",
        "///third_party/go/github.com_google_uuid//:uuid",
        "//internal/domain",
    ],
)
