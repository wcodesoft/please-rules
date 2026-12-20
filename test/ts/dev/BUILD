subinclude("//build_defs/ts:ts")

ts_library(
    name = "greeting",
    srcs = ["greeting.ts"],
    module_name = "@test/dev_greeting",
)

ts_binary(
    name = "server",
    dev = True,
    main = "server.ts",
    deps = [
        ":greeting",
        "//test/ts/npm:clsx",
    ],
)

ts_bundle(
    name = "web",
    dev = True,
    dev_html = "index.html",
    format = "esm",
    main = "client.ts",
    deps = [
        ":greeting",
        "//test/ts/npm:clsx",
    ],
)

ts_bundle(
    name = "auto_web",
    dev = True,
    format = "esm",
    main = "client.ts",
    deps = [
        ":greeting",
        "//test/ts/npm:clsx",
    ],
)

gentest(
    name = "dev_hot_reload_test",
    data = {
        "auto_web_dev": [":auto_web_dev"],
        "auto_web_env": [":_auto_web#dev_env"],
        "please_ts": ["//tools/please_ts"],
        "script": ["verify_dev.py"],
        "server_dev": [":server_dev"],
        "server_env": [":_server#dev_env"],
        "srcs": [
            "client.ts",
            "greeting.ts",
            "index.html",
            "server.ts",
        ],
        "web_dev": [":web_dev"],
        "web_env": [":_web#dev_env"],
    },
    no_test_output = True,
    test_cmd = "python3 $DATA_SCRIPT",
    test_tools = {
        "BUN": ["//tools/ts_toolchain:toolchain|bun"],
    },
)
