_VERSION = "1.1.0"

remote_file(
    name = "please_ts",
    binary = True,
    hashes = [
    "0291ee5458684845b0db5c702b44d742d8629e5e32530b888e51480ec0c8ea2e",  # linux_amd64
    "6e68a659dea3274b19079f20bb453827a8a53bcc1f826a49a8ea726c4dc339ba",  # linux_arm64
    "97deae4991a56bbefad701836c6cbeb1741c2ec1dce02c65ca7c2bf5117f555f",  # darwin_amd64
    "fbd032ca579ecb9ac6b3e99edb0df9670efe9b6208966be1946deea666f2b599",  # darwin_arm64
],
    url = f"https://github.com/wcodesoft/please-rules/releases/download/ts-v{_VERSION}/please_ts-{_VERSION}-{CONFIG.OS}_{CONFIG.ARCH}",
    visibility = ["PUBLIC"],
)
