go_library(
    name = "service",
    srcs = [
        "access.go",
        "attention.go",
        "bulk.go",
        "invite.go",
        "request.go",
        "review.go",
        "service.go",
        "tree.go",
        "uses.go",
    ],
    visibility = [
        "//cmd/punkd:all",
        "//internal/api:all",
        "//internal/cli:all",
        "//internal/eval:all",
        "//internal/mcpserver:all",
        "//internal/orgsync:all",
    ],
    deps = [
        "///third_party/go/github.com_google_uuid//:uuid",
        "//internal/domain",
        "//internal/embedder",
        "//internal/store",
    ],
)

go_test(
    name = "service_test",
    srcs = [
        "access_test.go",
        "attention_test.go",
        "bulk_test.go",
        "failure_test.go",
        "invite_test.go",
        "request_test.go",
        "review_test.go",
        "service_property_test.go",
        "service_test.go",
        "tree_test.go",
        "uses_test.go",
    ],
    deps = [
        ":service",
        "///third_party/go/github.com_google_uuid//:uuid",
        "///third_party/go/pgregory.net_rapid//:rapid",
        "//internal/domain",
        "//internal/embedder",
        "//internal/store",
        "//internal/store/memory",
    ],
)
