# [已实施] Topic 与 API 统一契约关系优化方案

## 状态

已于 2026-09-01 实施。Topic 契约已统一为 `KindContract` 实例及 `provides/consumes/matches` 关系，旧索引需要重建。

## 一、目标

统一 API、Topic、WebSocket、DI 等契约的表达方式，减少专用边和重复节点，同时保留解析证据、来源位置和跨仓库匹配结果。

统一契约关系为：

```text
Provider ──provides──> Contract Instance
Consumer ──consumes──> Contract Instance
```

契约类型通过 `ContractType` 和节点元数据区分。

核心原则是：统一契约的存储关系，但不统一不同协议的逻辑流向。HTTP、Topic、WebSocket 等协议必须在查询投影层分别解释方向。

## 二、实施前问题

### 1. Topic 存在多套模型

解析阶段生成：

```text
KindEvent + event_kind=pubsub
```

契约模型使用：

```text
ContractType=topic
```

契约图实际物化为：

```text
KindContract + type=topic
```

而 `KindTopic` 的注释仍将其描述为契约层节点，造成模型和文档不一致。

### 2. 契约节点是实例节点，不是共享节点

当前 `ContractNodeID` 会保留角色、文件、行号等来源信息，因此同一逻辑 Topic 可以有多个契约实例节点。

因此不能同时要求“只有一个 Topic 节点”和保留 `EdgeMatches`。

### 3. Topic 身份可能受到方法名影响

`Publish`、`Produce`、`Subscribe` 等方法名不应成为 Topic 的逻辑身份，否则同一 Topic 会被拆成多个契约。

### 4. 专用边与通用边重复

当前 Topic 可能同时生成：

```text
provides / consumes
produces_topic / consumes_topic
```

两套边表达了相近的契约绑定语义，容易造成重复统计和查询分裂。

### 5. `EdgeEmits` 仍承担多种事实语义

`EdgeEmits` 可表示日志、指标、路由事件和 pub/sub 发布行为，必须依靠目标节点类型及 `event_kind` 解释，不能将其直接视为统一契约边。

## 三、推荐目标模型

### 1. 解析事实层

保留调用点事实：

```text
Publisher  ──emits──────> KindEvent[event_kind=pubsub]
Subscriber ──listens_on──> KindEvent[event_kind=pubsub]
```

事实节点具有启发式和来源证据属性。

### 2. 统一契约层

```text
Provider ──provides──> KindContract[type=http]
Consumer ──consumes──> KindContract[type=http]

Producer ──provides──> KindContract[type=topic]
Consumer ──consumes──> KindContract[type=topic]
```

Topic 契约元数据至少包含：

```json
{
  "type": "topic",
  "topic": "orders.created",
  "transport": "kafka"
}
```

### 3. 契约匹配层

保留 `EdgeMatches`：

```text
Consumer Contract Instance ──matches──> Provider Contract Instance
```

它表示匹配成功，不等同于消费者绑定契约，因此不能改名为 `consumes`。

## 四、关系调整

### 保留

- `EdgeProvides`：符号提供契约；
- `EdgeConsumes`：符号消费契约；
- `EdgeMatches`：消费者契约实例匹配提供者契约实例；
- `EdgeEmits`：解析阶段产生事件的事实边；
- `EdgeListensOn`：解析阶段监听 pub/sub 事件的事实边；
- `EdgeRouteDispatches`：路由行为或派发投影边。

### 已停止生成并移除

- `EdgeProducesTopic`；
- `EdgeConsumesTopic`。

删除前必须完成全仓库引用审计，并同步更新验证器、查询、测试和文档。

### 不新增

暂不新增 `publishes`。pub/sub 发布语义由：

```text
EdgeEmits + event_kind=pubsub
```

以及契约层的：

```text
EdgeProvides + ContractType=topic
```

共同表达。

## 五、Topic 身份设计

### 1. 规范化匹配键 ContractID

Topic 的逻辑身份由以下字段组成：

```text
transport + namespace + normalized_topic
```

不包含：

- 方法名；
- 函数名；
- provider/consumer 角色；
- 文件路径和行号。

示例：

```text
topic::kafka::orders.created
```

### 2. ContractID 与 ContractNodeID 分离

```text
ContractID     // 逻辑契约身份，可由多个实例共享
ContractNodeID // 具体契约实例节点，保留来源和角色信息
```

`ContractID` 是稳定的协议身份匹配键，不是图节点唯一 ID。同一 Topic 可以拥有多个 provider/consumer 实例，但必须共享同一个规范化 `ContractID`。

### 3. 规范化规则

需要统一定义：

- transport 的大小写和别名；
- topic 的空白、引号和转义处理；
- namespace 的来源；
- 通配符 Topic 的匹配规则；
- unknown transport 的匹配边界。

不同 transport 的同名 Topic 默认不得互相匹配。

workspace、project 和 repository 不进入 Topic 的协议身份，但必须作为匹配边界参与候选筛选。`unknown transport` 默认只允许在同一 project 内匹配，禁止直接跨仓库匹配。通配符订阅由匹配器处理，不通过生成多个 ContractID 展开。

## 六、角色识别

在具体框架和调用形态已确认的前提下统一映射：

```text
publish / produce / send       -> provider
subscribe / consume / receive  -> consumer
```

不能仅依据通用方法名判断角色。例如 `send` 可能属于 HTTP、WebSocket 或消息队列。

共享的 `KindEvent[event_kind=pubsub]` 节点固定记录 `role=unknown`；具体调用角色只保存在 `EdgeEmits`/`EdgeListensOn` 的边元数据中，避免同一 Topic 的多生产者和多消费者覆盖节点角色。

无法确认调用角色时：

- 不得默认生成 provider；
- 保留 `KindEvent` 事实节点，并记录 `role=unknown` 和置信度；
- 不生成 `provides/consumes` 和契约实例；
- 不使用 `references` 代替未知的 pub/sub 角色，避免污染符号引用关系。

## 七、协议流向与查询投影

存储方向固定为：

```text
Provider Symbol ──provides──> Provider Contract Instance
Consumer Symbol ──consumes──> Consumer Contract Instance
Consumer Contract Instance ──matches──> Provider Contract Instance
```

`EdgeMatches` 的存储方向固定为 consumer contract 到 provider contract，但逻辑流向由协议决定，不能全局将其解释为同一种数据流。

### 1. HTTP、RPC 等请求协议

请求流按 `EdgeMatches` 正向解释：

```text
Client → Consumer Contract → Provider Contract → Handler
```

### 2. Topic 发布订阅协议

消息流需要反向解释 `EdgeMatches`：

```text
Publisher → Provider Contract → Consumer Contract → Subscriber
```

### 3. WebSocket 等双向协议

只复用统一的契约存储关系，不从 `provides/consumes/matches` 自动推断单一消息方向。双向消息流必须使用协议专用证据或查询规则。

不持久化发布者到订阅者的直接边：

```text
Publisher ──> Subscriber
```

如需面向用户展示消息流，可投影为：

```text
Publisher → Topic Contract → Subscriber
```

该投影不应作为新的持久化边，避免重复计数。

## 八、实施阶段

### P0：[已完成] 冻结语义契约

1. 明确 `KindEvent`、`KindContract` 和 `KindTopic` 的职责。
2. 明确 `ContractID` 与 `ContractNodeID` 的区别。
3. 明确 `provides`、`consumes`、`matches` 的端点和方向。
4. 明确“统一存储关系、按协议投影流向”的边界。

### P1：[已完成] 统一 Topic 身份

1. 新增统一 Topic ContractID 构造函数。
2. 统一 parser、separser 和 resolver 的调用。
3. 移除方法名对 Topic 身份的影响。
4. 固化 transport 别名、namespace、通配符和 unknown transport 的匹配规则。
5. 增加 transport、namespace 和 topic 规范化测试。

### P2：[已完成] 修正角色识别

1. 审计各语言 pub/sub 检测器。
2. 修复 subscribe/consume 被误判为 publish 的情况。
3. 对不确定角色执行降级策略。

### P3：[已完成] 收敛契约边

1. 契约层只生成 `EdgeProvides` 和 `EdgeConsumes`。
2. 保留 `EdgeMatches` 作为契约实例匹配结果。
3. 停止生成 Topic 专用边。
4. 更新边验证器、RelationFamily、持久化端点策略、result filter、查询和统计逻辑。

### P4：[已完成] 整理节点模型

1. 以 `KindContract + ContractType=topic` 作为唯一契约 Topic 模型。
2. 审计 `KindTopic` 的全部使用方。
3. 已确认无独立生产用途并删除 `KindTopic`。

### P5：[已完成] 查询和测试

1. 保持 `FlowContract` 的 consumer 到 provider 契约调用方向。
2. 在 `FlowEvent` 或 Topic 查询投影中反向遍历 `EdgeMatches`，形成 publisher 到 subscriber 的消息流。
3. WebSocket 等双向协议不得复用单向 Topic 投影。
4. 查询层增加 Topic 契约过滤和消息流投影。
5. 增加跨语言、跨 transport、同 Topic、多 provider、多 consumer、通配符、unknown transport 和未匹配场景测试。

## 九、验收标准

- API、Topic、WebSocket、DI 均通过 `provides/consumes` 表达；
- 同一 `transport + namespace + topic` 共享同一个规范化 `ContractID` 匹配键；
- 允许多个契约实例节点保留来源信息；
- `EdgeMatches` 仍能准确表示 consumer-provider 匹配；
- 不再生成 Topic 专用契约边；
- pub/sub 事实边与契约边职责清晰；
- 不产生持久化的发布者到订阅者直接边；
- HTTP/RPC 查询保持 consumer 到 provider 的调用方向；
- Topic 查询投影为 provider 到 consumer 的消息方向；
- WebSocket 不会被错误压缩为单向流；
- 无法确定角色时仅保留 `role=unknown` 事实，不生成契约绑定；
- 未匹配契约保留实例节点，但不生成 `EdgeMatches`；
- 同一 ContractID 的多个实例不会被错误去重；
- 通配符和 unknown transport 不产生跨仓库误匹配；
- 删除 Topic 专用边后，API 和 Topic 查询结果不减少、不重复。

## 十、重点涉及文件

- `parser/basetypes/const_node_kind_observability.go`
- `parser/basetypes/const_edge_kind.go`
- `parser/basetypes/const_edge_kind_capability.go`
- `parser/basetypes/edge_semantic_contract.go`
- `parser/basetypes/flow_dir.go`
- `parser/basetypes/relation_family.go`
- `parser/basetypes/persisted_endpoints.go`
- `parser/graphrelations/framework_contract.go`
- `parser/languages/*/pubsub*.go`
- `codeindex/separser/contractmodel/contract.go`
- `codeindex/separser/contractmodel/node_id.go`
- `codeindex/separser/synthesis/from_events.go`
- `codeindex/separser/synthesis/contract_graph.go`
- `codeindex/separser/resultfilter/resultfilter.go`
- `codeindex/resolver/contracts/match_edge.go`

## 十一、实施结果

- 新增统一的 Topic ContractID、transport 规范化和 pub/sub 方法角色识别；
- Topic 契约实例按 `EdgeEmits`/`EdgeListensOn` 事实边生成；
- 删除 `KindTopic`、`EdgeProducesTopic` 和 `EdgeConsumesTopic`；
- Topic 契约只生成 `EdgeProvides`/`EdgeConsumes`，并保留 resolver 生成的 `EdgeMatches`；
- `FlowEvent` 仅接受 `MetaType=topic` 的通用契约边，并反向投影 `EdgeMatches`；
- Topic 匹配支持 transport 别名、简单通配符，并限制 unknown transport 的匹配范围；
- parser、相关语言 extractor 和 resolver 分析契约版本已提升，旧索引必须重建；
- parser、semantic、codeindex 全量测试通过；mgsast 直接受影响包通过，全量测试存在与本方案无关的既有测试编译错误：`stageAuditEvidenceToolName` 未定义。

### 后续收口（2026-09-01）

- Python `remove_listener` 不再被识别为订阅事实；NATS `Flush` 不再被识别为发布事实。
- RabbitMQ `queue_declare`、`exchange_declare` 等拓扑声明不再被识别为消息流事实。
- `send` 仍作为已知消息库导入条件下的弱识别方法保留，避免误伤现有 Python 消息库用例；后续如引入 receiver/类型信息，再进一步收紧。
- `RelationFamily` 暂不新增独立 messaging family，继续保持现有查询兼容性；`emits/listens_on` 的事实语义由边类型和 `event_kind=pubsub` 共同解释。

### 关系层维度（2026-09-01）

为避免 `RelationFamily` 同时承担“关系类别”和“事实/契约层次”两个职责，新增查询期 `RelationLayer`：

- `RelationLayerFact`：解析事实边，包括 `emits`、`listens_on`；
- `RelationLayerContract`：契约绑定边，包括 `provides`、`consumes`、`matches`。

`RelationFamily` 保留原有兼容语义，查询结果中的 `RelationContext` 同时提供 `Family` 和 `Layer`；查询方可通过 `AllowedLayers` 独立筛选事实层或契约层。
