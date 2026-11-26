# RelationFamily 与 RelationLayer 统一关系描述结构方案

## 1. 背景

当前关系分类由 `relation_family.go` 与 `relation_layer.go` 分别维护。调用方需要先通过 `EdgeKind` 查询 family，再通过另一套逻辑查询 layer，容易产生重复映射、分类漂移，以及事实边与契约边混淆的问题。

本方案采用“方案2”：保留 `EdgeKind` 作为持久化关系的唯一原子键，并用一个统一目录描述每个关系的 family 与 layer。

## 2. 目标

- 关系分类只有一个权威目录。
- 只保留一个关系描述结构体：`RelationDescriptor{Family, Layer}`。
- `EdgeKind` 不放入描述体，避免与 map key 和 `Edge.Kind` 重复。
- `emits`、`listens_on` 明确属于事实层事件关系，不再归入契约层。
- `provides`、`consumes`、`matches` 属于契约层契约关系。
- 查询、调用路径和上下文统一从 `DescribeRelation(EdgeKind)` 获取分类。
- 不保留旧版 API 兼容层；项目处于开发阶段，直接完成源码迁移。

## 3. 目标模型

```go
type RelationDescriptor struct {
    Family RelationFamily
    Layer  RelationLayer
}

func DescribeRelation(kind EdgeKind) (RelationDescriptor, bool)
```

`EdgeKind` 仍是边上的唯一关系类型；`RelationDescriptor` 只提供查询分类，不序列化到边上。

## 4. 分类规则

| 关系 | Family | Layer |
| --- | --- | --- |
| `emits`、`listens_on` | `event` | `fact` |
| `provides`、`consumes`、`matches` | `contract` | `contract` |
| `tests`、`covered_by` | `analysis` | `fact` |
| 其他已知关系 | 保持原 family | `fact` |

其中 `emits/listens_on` 只表示解析到的发布、监听事实；契约匹配通过 Topic/API 契约节点上的 `provides/consumes` 表达。

## 5. 实施内容

1. 新增 `basetypes/relation_descriptor.go`，合并 family、layer 类型、常量、关系目录和查询辅助函数。
2. 删除 `relation_family.go`、`relation_layer.go`，消除两套独立映射源。
3. 删除 `EdgeKindFamily`、`EdgeKindLayer` 等旧分类入口，调用方改用 `DescribeRelation`。
4. `graphquery.RelationContext` 只保存一个 `RelationDescriptor` 字段，并保留关系证据与解析来源。
5. 过滤器和调用路径根据描述体的 `Family/Layer` 进行筛选。
6. 更新测试，覆盖目录完整性、事件/契约层边界、筛选、调用路径和上下文输出。
7. 更新 `implementation-notes.md`，记录分类权威性与 breaking change 决策。

## 6. 非目标

- 不新增数据库迁移。
- 不改变持久化 `EdgeKind` 字符串。
- 不生成发布者到订阅者的直接持久化边。
- 不保留旧版函数别名或双写分类字段。

## 7. 验收标准

- 所有已知 `EdgeKind` 恰好拥有一个完整描述体。
- `emits/listens_on` 查询为 `event/fact`。
- `provides/consumes/matches` 查询为 `contract/contract`。
- 查询过滤与调用路径不再调用独立的 family/layer 映射函数。
- 相关模块测试通过，完整 workspace 测试作为最终验收门禁。

## 8. 实施复盘

实施后重点检查：是否仍有重复目录、旧 API 残留、上下文输出字段重复，以及未知 `EdgeKind` 是否被安全处理。若测试发现分类遗漏，必须补充权威目录及表驱动测试，不恢复旧版兼容入口。
