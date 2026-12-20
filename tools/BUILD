_VERSION = "1.0.0"

remote_file(
    name = "please_ts",
    binary = True,
    hashes = [
    "5febe80641583ee48fe6321a13e662f13fb26c25c8b77fcfcfe2551db993213c",  # linux_amd64
    "3cdb43a9fc824196cbc9f03c11be986d1e51562be9de44d63b6618d4611b1f63",  # linux_arm64
    "dada52eaa61ff17dfdcfc75c0bca6bd61ecfdc1cf18a13969332644db474b6f4",  # darwin_amd64
    "0ff8fb625ab43b3353214c141af1170c774995332307f6ece80f7e9be3e26255",  # darwin_arm64
],
    url = f"https://github.com/wcodesoft/please-rules/releases/download/ts-v{_VERSION}/please_ts-{_VERSION}-{CONFIG.OS}_{CONFIG.ARCH}",
    visibility = ["PUBLIC"],
)
