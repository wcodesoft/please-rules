subinclude("///go//build_defs:go")

go_library(
    name = "bunenv",
    srcs = ["bunenv.go"],
    visibility = ["//tools/please_ts/..."],
    deps = [
        "//tools/please_ts/importmap",
        "//tools/please_ts/npmcache",
        "//tools/please_ts/semver",
    ],
)

go_test(
    name = "bunenv_test",
    srcs = ["bunenv_test.go"],
    deps = [
        ":bunenv",
        "//tools/please_ts/importmap",
        "//tools/please_ts/npmcache",
    ],
)
