subinclude("///go//build_defs:go")

go_library(
    name = "dev",
    srcs = [
        "prepare.go",
        "run.go",
    ],
    visibility = ["//tools/please_ts/..."],
    deps = [
        "//tools/please_ts/bunenv",
        "//tools/please_ts/importmap",
    ],
)

go_test(
    name = "dev_test",
    srcs = [
        "prepare_test.go",
        "run_test.go",
    ],
    deps = [
        ":dev",
        "//tools/please_ts/importmap",
    ],
)
