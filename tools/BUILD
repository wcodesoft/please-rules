_VERSION = "1.2.0"

remote_file(
    name = "please_ts",
    binary = True,
    hashes = [
    "2ee22adbfce1487d5f4ab6ae95e42809b56dd3860a4062bcf1c1f6d44389b7ae",  # linux_amd64
    "905b0bb3889c453173211e46a65942ebf9a9d5bd4ff36278e3563c07100fcffd",  # linux_arm64
    "5fee7dd2e68a4da9241909c08f2842c73cbfaf77491d5fbe27f784582bc8a5a9",  # darwin_amd64
    "27d74f5494159e86f512e613d5e98809668e5d8fa02ce4c6548b0c29eca7c713",  # darwin_arm64
],
    url = f"https://github.com/wcodesoft/please-rules/releases/download/ts-v{_VERSION}/please_ts-{_VERSION}-{CONFIG.OS}_{CONFIG.ARCH}",
    visibility = ["PUBLIC"],
)
