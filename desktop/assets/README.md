# 桌面图标的来源与尺寸检查

[`icon.svg`](icon.svg) 是项目自行绘制的矢量原稿。[`icon.png`](icon.png) 是在 macOS 上用 `sips` 从原稿生成的 1024 × 1024 像素资源。[桌面打包配置](../package.json)引用 PNG，两者都没有复用第三方产品标识。

在 macOS 上，从仓库根目录检查打包实际使用的 PNG。输出中的 `pixelWidth` 和 `pixelHeight` 都应为 1024。

```sh
sips -g pixelWidth -g pixelHeight desktop/assets/icon.png
```

如果修改了原稿，先在 macOS 重新生成 PNG，再把同一份 SVG 复制给工作台。最后一条命令没有输出且返回 0，表示两个入口使用了相同的矢量标识。

```sh
sips -s format png desktop/assets/icon.svg --out desktop/assets/icon.png
cp desktop/assets/icon.svg internal/webui/assets/yhc.svg
cmp desktop/assets/icon.svg internal/webui/assets/yhc.svg
```

核对 PNG 的尺寸和透明边缘，再做[桌面打包检查](../../docs/contributing/desktop-packaging.md)。
