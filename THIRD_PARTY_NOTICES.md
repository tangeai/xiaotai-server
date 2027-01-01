# Third-party notices

本仓库源代码采用根目录 `LICENSE` 所述的 MIT License。依赖项和预编译第三方组件继续受各自许可证及服务条款约束。

Go 与 npm 依赖的具体版本记录在 `go.mod`、`go.sum` 和各 `package-lock.json` 中。发行方应在发布流程中生成依赖许可证清单，并按对应许可证保留必要声明。

## Admin 数据概览

- [Apache ECharts 5.6.0](https://github.com/apache/echarts/tree/5.6.0) 使用 Apache-2.0。Copyright 2017-2024 The Apache Software Foundation. This product includes software developed at The Apache Software Foundation (https://www.apache.org/). 随附 [ECharts、d3 和 zrender 的许可及声明](thing-connect/admin/admin-web/public/assets/overview-licenses.txt)。
- [GeoNames cities15000](https://download.geonames.org/export/dump/cities15000.zip) 城市坐标按 [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) 使用，见[数据说明](https://download.geonames.org/export/dump/readme.txt)。源压缩包 SHA-256 为 `00f26d4f0e87784054345585b8b1a181435eb43a575712e7139e4bee3efb83f5`。坐标表选取城市或州盟驻地近似点，按服务端区划名称重排为经度、纬度。未匹配的城市仅列入排行。
- 城市点位不包含行政边界。构建未附带中国底图，无适用审图号。[DataV GeoAtlas 的版权说明](https://help.aliyun.com/zh/datav/datav-7-0/user-guide/datav-geoatlas-widgets/) 指向高德，未核实边界再分发权限。使用底图前需核验来源、授权及[适用于最终展示内容的审图信息](https://ghzyj.sh.gov.cn/hyxw/20230222/c97d40c87fc84a0f8cd414a6bf2b8fb9.html)。
