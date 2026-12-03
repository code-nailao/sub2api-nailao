# 支付网络图标来源

图标只用于标识收款网络，不表示网络方或钱包对本站的背书。保留原素材，使用原版支付选择器等比显示，不重新绘制标志。

| 文件 | 来源 | 原图尺寸 |
| --- | --- | --- |
| `arbitrum.png` | [币安 Wallet 网络图标](https://bin.bnbstatic.com/image/admin_mgs_image_upload/20250303/63991f72-1c93-4982-94f6-a6a30df4882e.png)，公开接口的 Arbitrum `chainIconUrl` | 200 × 200 |
| `bnb-chain.png` | [币安 Wallet BSC 网络图标](https://bin.bnbstatic.com/static/web3-ui/chain-logo/bsc.png)，公开网络选择器使用的图片 | 200 × 200 |
| `ethereum.png` | [币安 Wallet Ethereum 网络图标](https://bin.bnbstatic.com/static/web3-ui/chain-logo/eth.png)，公开网络选择器使用的图片 | 200 × 200 |
| `tron.png` | [币安 Wallet TRON 网络图标](https://bin.bnbstatic.com/image/admin_mgs_image_upload/20250303/531595e7-7726-4f75-8a90-c08665d22828.png)，公开接口的 TRON `chainIconUrl` | 200 × 200 |

四种素材均来自币安 Wallet 的网络图标字段或网络选择器；TRON 以其 USDT 资产查询返回的 `chainIconUrl` 确认，不使用其他网络上的 TRX 代币图标。没有对币安手机 App 做逐像素比对。

素材位于 `frontend/src/assets/icons/networks/`，均为 PNG，随前端构建打包，充值时不请求第三方图片。

标志和商标权归相应权利人。来源可公开访问不等于授予开源许可证；仓库的代码许可证不授予商标权，也不把这些素材重新授权为项目自有作品。使用仍须遵循相应权利人的规则。
