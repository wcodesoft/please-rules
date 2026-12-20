_VERSION = "1.0.1"

remote_file(
    name = "please_ts",
    binary = True,
    hashes = [
    "c1fe1f670e940d70b52f6ce0653ae15a2ededb46afa88cf59688ee008d16f97d",  # linux_amd64
    "7bef89e64a10dbbc041f98518ebbdb5884def8dcc669d87c55377b59a05e68f5",  # linux_arm64
    "367d11de266759205551d698abeaff46d3c10fb868d8f142bec700cbe7b9b3b0",  # darwin_amd64
    "c2511dd1e797706241fd58b6c6f392798d97eeb40e60d9e3d0a843ff12098f2d",  # darwin_arm64
],
    url = f"https://github.com/wcodesoft/please-rules/releases/download/ts-v{_VERSION}/please_ts-{_VERSION}-{CONFIG.OS}_{CONFIG.ARCH}",
    visibility = ["PUBLIC"],
)
