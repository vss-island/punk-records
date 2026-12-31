go_library(
    name = "memory",
    srcs = [
        "embeddings.go",
        "invites.go",
        "keys.go",
        "memory.go",
        "org.go",
        "similar.go",
        "uses.go",
        "versions.go",
    ],
    visibility = [
        "//cmd/punkd:all",
        "//internal/api:all",
        "//internal/cli:all",
        "//internal/eval:all",
        "//internal/mcpserver:all",
        "//internal/orgsync:all",
        "//internal/service:all",
    ],
    deps = [
        "///third_party/go/github.com_google_uuid//:uuid",
        "//internal/domain",
        "//internal/store",
    ],
)

go_test(
    name = "memory_test",
    srcs = ["memory_test.go"],
    deps = [
        ":memory",
        "//internal/store/storetest",
    ],
)
