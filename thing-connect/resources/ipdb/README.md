# 离线 IP 数据文件

此目录仅放置 `qqwry.dat`、`GeoLite2-City.mmdb`、`GeoLite2-ASN.mmdb`。库文件不提交 Git，发布到 Admin 私有目录；准备与传输方式见 [Admin 说明](../../admin/admin-server/README.md#ip-中文归属地)。

在 `thing-connect/` 下运行 `go test ./internal/iplocation -count=1` 会使用本目录中的三个库。若库文件存放在其他位置，可通过 `THING_CONNECT_IPDB_TEST_DIR` 指定绝对路径。
