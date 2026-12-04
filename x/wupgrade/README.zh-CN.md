# 按区块时间调度软件升级

[English](./README.md)

`wupgrade` 负责根据目标时间确定升级高度，标准模块 `x/upgrade` 负责在该高度执行升级。治理提案通过并执行后，链按以下规则处理目标时间 `T`：

| 区块 | 使用的程序 | 发生什么 |
| --- | --- | --- |
| `H`（触发区块） | 旧版 `med` | 这是第一个区块头时间戳大于或等于 `T` 的区块。在该区块的 `EndBlock` 阶段，`wupgrade` 创建高度为 `H+1` 的标准升级计划。 |
| `H+1`（升级区块） | 新版 `med` | `x/upgrade` 执行与计划名称匹配的升级处理器（handler）。 |

判断是否到达 `T`，用的是**区块头时间戳，而不是节点的本地时钟**。如果链在 `T` 前停止出块，计划会等到恢复出块后再触发。因此，`T` 不是切换程序或完成升级的截止时间。

## 启用按时间升级

- **从 v3 RC1 升至 RC2：** RC1 不能按时间调度自身的升级。请提交标准的按高度升级提案，计划名称必须是 `v3.0.0.rc2`。到达升级高度后再切换到 RC2；如果使用 Cosmovisor，新程序的路径是 `cosmovisor/upgrades/v3.0.0.rc2/bin/med`。RC2 会按需添加 `wupgrade` 存储并初始化模块，不必再提交 `enable-time-upgrades` 提案。不要提前用 RC2 打开旧版数据库。
- **已启用 `wupgrade` 的链：** 为兼容已有计划，仍保留 `enable-time-upgrades` 处理器。执行 `v3.0.0.rc2` 升级时，若 `wupgrade` 存储已存在（包括创世时就存在的情况），会保留其数据，不会重复添加。
- **现有 v2 链：** 先用最初的 v3 版本完成 v2 到 v3 的升级，再按现有 v3 链的步骤操作。
- **新链：** 如果创世时已包含 `wupgrade` 模块，则无需单独升级以启用它。

后续每次按时间升级，都应**在 `T` 之前将新版 `med` 分发到各节点，但仍运行旧版**。新版必须注册与计划名称完全一致的处理器。使用 Cosmovisor 时，将新版程序预先放到该升级名称对应的目录。不要等高度确定后才分发：`H` 一旦提交，下一个区块就需要新版程序。

标准的按高度升级仍然可用。如果需要提前与 IBC 对手链协调升级高度和证明，请使用按高度升级提案。

## 在已运行 RC2 的私链上演练

从仓库根目录运行 [test_time_upgrade.sh](../../scripts/test_time_upgrade.sh)。宿主机需要安装 Bash、`jq`、Python 3.7+，以及支持 `wupgrade` 的 `med`。将环境变量 `NODE_HOME` 指向存放测试密钥环的验证人节点目录，`NODE` 指向该节点的 RPC 地址。脚本不会管理容器；只有 `propose` 和 `vote` 会广播交易。

将 `NAME` 替换为**下一版本实际注册的处理器名称**。目标时间要晚于整个投票期结束的时间，并为提案上链预留余量。带 UTC 偏移的时间（如 `+08:00`）要用引号包起来，作为一个参数传入：

```bash
drill() { bash scripts/test_time_upgrade.sh "$@"; }
NAME=vNEXT
T='2030-06-01 16:30:00 +08:00'

drill preview "$NAME" "$T"       # 只预览提案：检查 target_time，此时还没有升级高度
drill propose "$NAME" "$T"       # 提交提案，记下返回的 proposal_id
# 将 ID 设为上一步返回的 proposal_id，再投票；每个密钥名都是独立参数
drill vote "$ID" "$NAME" "$T" val1 val2 val3 val4
drill pending "$NAME" "$T"       # 提案通过并执行后、计划触发前查询
drill wait-halt "$NAME"          # 只检查本节点的 data/upgrade-info.json
# 确认旧进程已停止，保留原节点数据，通过原来的进程管理工具将各验证人切换到新版
drill verify "$NAME" "$T"        # 等新版提交了升级高度之后的区块再验证
```

`verify` 会读取保留的区块头，检查 `time(H-1) < T <= time(H)`，核对 `H` 上的 `time_upgrade_resolved` 事件，并确认实际升级高度为 `H+1`、链已继续出块。不使用节点或密钥进行离线测试时，可运行 `bash scripts/tests/time_upgrade_mock.sh`。

## 手动提交提案

将以下模板保存为 `proposal.json`，替换升级名称、UTC 目标时间、押金金额和代币单位。`authority` 必须填写 `GET /cosmos/upgrade/v1beta1/authority` 返回的治理模块地址，**不是提案人的地址**。不仅在提交时，**治理执行提案时**目标时间也必须仍在未来。下面的 `08:30:00Z` 与上例的 `16:30:00 +08:00` 是同一时刻。

```json
{
  "messages": [
    {
      "@type": "/metaearth.wupgrade.MsgScheduleTimeUpgrade",
      "authority": "<governance-module-address>",
      "plan": {
        "name": "vNEXT",
        "target_time": "2030-06-01T08:30:00Z",
        "info": ""
      }
    }
  ],
  "metadata": "",
  "deposit": "<deposit-amount-and-denom>",
  "title": "升级到 vNEXT",
  "summary": "在区块时间首次达到目标时间后的下一个区块执行 vNEXT 升级。",
  "expedited": false
}
```

`info` 字符串会原样复制到按高度执行的计划中。提交命令：

```sh
med tx gov submit-proposal proposal.json --from <proposer-account> --chain-id <chain-id>
```

## 取消或改期

要取消尚未转换为高度计划的时间计划，请提交包含以下 `messages` 数组的治理提案。`name` 必须与待执行计划的名称完全一致。要改期，在同一份提案中依次放入两条消息：先取消原计划，再提交带新目标时间的 `MsgScheduleTimeUpgrade`。

```json
[
  {
    "@type": "/metaearth.wupgrade.MsgCancelTimeUpgrade",
    "authority": "<governance-module-address>",
    "name": "vNEXT"
  }
]
```

## 查询计划

| 查询时机 | REST 接口 | 核对内容 |
| --- | --- | --- |
| 提案已执行，`H` 尚未提交 | `GET /metaearth/wupgrade/pending` | 待触发的计划名称和目标时间。 |
| `H` 已提交，升级尚未执行 | `GET /cosmos/upgrade/v1beta1/current_plan` | 标准计划中的升级高度应为 `H+1`；此时待触发的时间计划已清除。 |
| 升级已执行 | `GET /cosmos/upgrade/v1beta1/applied_plan/vNEXT` | 将 `vNEXT` 换为实际计划名称，查询该升级的执行高度。 |

## 计划冲突与事件

同一时间只能有一个待触发的时间计划。**标准高度计划优先：**

- 如果已有高度计划，`wupgrade` 会拒绝新的时间计划。
- 如果等待时间计划触发期间出现了高度计划，`wupgrade` 会保留高度计划，在 `EndBlock` 清除时间计划，并发出 `time_upgrade_superseded` 事件。即使后来取消高度计划，也不会自动恢复原时间计划。
- 标准的高度计划取消消息不能取消待触发的时间计划。要取消时间计划，必须在它转换为高度计划前使用 `MsgCancelTimeUpgrade`。

治理设定时间计划时会发出 `time_upgrade_scheduled`，取消时会发出 `time_upgrade_cancelled`。确定升级高度时会发出 `time_upgrade_resolved`：该事件出现在 `H`，其中的 `height` 指向实际升级高度 `H+1`。

**不要提前切换程序。** 当时间计划仍待触发时，如果当前程序已包含目标升级处理器，`wupgrade` 会在 `PreBlock` 阶段报错。必须先让旧版提交 `H`。提案通过前还没有待触发的计划，因此该检查无法发现这一阶段的提前切换。
