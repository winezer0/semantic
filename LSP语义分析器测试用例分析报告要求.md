# LSP 语义分析报告要求文档

---

## 一、报告概述

- **测试范围**: 明确指出本次 LSP 语义增强测试覆盖的语言 / 服务列表（如 Go: gopls, TypeScript: typescript-language-server, Python: pyright 等）。
- **测试用例**: 说明对应的测试用例名称及测试目标。
- **测试时间**: 记录报告生成日期。
- **测试结果**: 简要说明测试通过或失败情况，并提供各语言测试耗时。

## 二、语义增强源文件概览

### 2.1 文件列表

- **文件列表**: 列出所有参与语义增强的源文件。
- **文件信息**: 对于每个文件，提供其文件路径、所属包、代码行数以及简要说明。

| 文件路径 | 包 | 行数 | 说明 |
| :--------- | :----- | :--- | :--- |
| `path/to/file1.ext` | `package_name` | `XXX` | `文件功能描述` |
| `path/to/file2.ext` | `package_name` | `YYY` | `文件功能描述` |

### 2.2 预期语义信息

- 对每个源文件，说明预期的语义信息：
  - 预期存在的节点类型（函数、类型、变量等）
  - 预期应被 LSP 语义增强所确认/新增的边类型
  - 预期被补充的节点元数据

## 三、语义增强结果分类与数量统计

### 3.1 每个文件的增强统计

- 针对每个参与语义增强的源文件，提供 LSP Provider 执行后的统计结果。

| 文件 | Provider | NodesEnriched | EdgesConfirmed | EdgesAdded | EdgesRefuted | Coverage% |
| :--- | :------- | :------------ | :------------- | :--------- | :----------- | :-------- |
| `file1.ext` | `gopls` | `X` | `Y` | `Z` | `W` | `xx.x%` |
| `file2.ext` | `gopls` | `A` | `B` | `C` | `D` | `xx.x%` |
| **合计** | | `总富化节点数` | `总确认边数` | `总新增边数` | `总剔除边数` | `平均覆盖率` |

### 3.2 边变更类型分布（总计）

- 统计所有文件的语义增强对边的完整更新信息，这是报告的重点内容。

#### 3.2.1 新增的边 (EdgesAdded)

- 列出 LSP 语义分析新增的关联边，这些边在原始 AST 解析中不存在或为未解析的 stub 边。

| 边类型 | 源节点 | 目标节点 | 文件 | 行号 | 说明 |
| :------- | :------- | :------- | :--- | :--- | :--- |
| `EdgeKind` | `FromNode` | `ToNode` | `file.ext` | `L` | `解析方式（调用链/实现关系/类型层级）` |

#### 3.2.2 确认的边 (EdgesConfirmed)

- 列出被 LSP 语义分析确认（提升置信度）的已有边，这些边原本由 AST 解析生成但置信度较低。

| 边类型 | 源节点 | 目标节点 | 文件 | 行号 | 原置信度 | 新置信度 |
| :------- | :------- | :------- | :--- | :--- | :------- | :------- |
| `EdgeKind` | `FromNode` | `ToNode` | `file.ext` | `L` | `0.5` | `1.0` |

#### 3.2.3 剔除的边 (EdgesRefuted)

- 列出被 LSP 语义分析识别为误报并删除的边。

| 边类型 | 源节点 | 原目标节点 | 文件 | 行号 | 剔除原因 |
| :------- | :------- | :--------- | :--- | :--- | :------- |
| `EdgeKind` | `FromNode` | `OldToNode` | `file.ext` | `L` | `类型不匹配/引用不存在` |

### 3.3 节点元数据补充分布

- 统计不同类型节点的语义元数据补充情况。

| 节点类型 | 已补充数量 | 补充字段 | 补充来源 |
| :------- | :--------- | :------- | :------- |
| `Function` | `X` | `semantic_type` | `textDocument/hover` |
| `Method` | `Y` | `semantic_type` | `textDocument/hover` |
| `Variable` | `Z` | `semantic_type` | `textDocument/hover` |

## 四、准确性分析

### 4.1 完全正确的增强

- 列举出 LSP 语义增强结果与源代码语义完全一致的场景，如：
  - `textDocument/hover` 正确解析函数/变量类型签名
  - `textDocument/implementation` 正确发现接口实现关系
  - `callHierarchy/incomingCalls` 正确发现调用链
  - `typeHierarchy/supertypes` 正确发现类型继承关系
  - `textDocument/references` 正确发现所有引用

### 4.2 部分正确的增强

- 列举出语义增强存在局限性或部分准确的场景，说明具体情况及原因：
  - 跨语言调用解析不完整
  - 泛型/模板实例化解析限
  - 动态派发无法完全解析
  - 宏/代码生成场景的局限

### 4.3 精度统计

| 指标 | 值 |
| :--- | :--- |
| 总参与增强文件数 | `Value` |
| 总富化节点数 | `Value` |
| 总确认边数 | `Value` |
| 总新增边数 | `Value` |
| 总剔除边数 | `Value` |
| 断言通过率 | `Value` |
| 平均语义覆盖率 | `Value` |

## 五、缺陷与不足

### 5.1 缺陷列表

- 详细记录 LSP Provider 当前存在的缺陷和不足。

| ID | 缺陷描述 | 严重程度 | 影响范围 |
| :--- | :--------- | :--------- | :--------- |
| `D1` | `缺陷详细描述` | `高/中/低` | `受影响的语言/功能` |

### 5.2 缺陷原因分析

| 缺陷 | 根本原因 |
| :--- | :--------- |
| `D1` | `根本原因分析（如 LSP 协议限制、Provider 实现不完善、超时处理等）` |

### 5.3 优化方案

| 缺陷 | 优化建议 | 优先级 |
| :--- | :--------- | :--------- |
| `D1` | `具体优化措施（如修改配置、增加回退策略、调整超时等）` | `高/中/低` |

## 六、语义增强图分析（重点）

### 6.1 调用链增强

- 展示 AST 解析中原有的调用边与 LSP 增强后确认/新增的调用边对比。

```
函数调用链（增强前）:
FunctionA
 └─ calls(UNRS) → UnresolvedTarget    -- 未解析的 stub 边

函数调用链（增强后）:
FunctionA
 └─ calls(CONFIRMED) → FunctionB      -- LSP callHierarchy 确认的边
      └─ param_of → ParamX
 └─ calls(NEW) → FunctionC             -- LSP 新增发现的调用边
```

### 6.2 接口实现关系增强

- 展示 AST 解析中已有的 implements/extends 边与 LSP 增强后确认/新增的关系。

```
接口实现关系（增强前）:
InterfaceX
 └─ implements(UNRS) → UnresolvedImpl   -- 未解析的实现

接口实现关系（增强后）:
InterfaceX
 ├─ implements(CONFIRMED) → ImplClassY  -- LSP implementation 确认
 └─ implements(NEW) → ImplClassZ        -- LSP 新增发现
```

### 6.3 类型层级增强

- 展示 LSP typeHierarchy 新增确认的父子类型关系。

```
类型层级（增强后）:
BaseType
 └─ extends(CONFIRMED) → ChildType      -- 类继承关系
      └─ overrides → ChildType.method()  -- 方法覆盖关系
```

### 6.4 节点元数据补充

- 展示 LSP hover 为节点补充的语义类型信息。

```
节点元数据（增强后）:
Node: FunctionA
 └─ semantic_type: "func(a string) (int, error)"   -- LSP hover 补充
 └─ semantic_source: "lsp-gopls"                   -- LSP origin 标记
```

## 七、测试覆盖质量评估

### 7.1 测试断言覆盖

| 断言类型 | 数量 | 说明 |
| :--------- | :--- | :--- |
| 节点存在断言 | `Count` | `验证特定节点是否存在` |
| 边存在断言 | `Count` | `验证特定边类型是否存在` |
| 边计数断言 | `Count` | `验证特定边类型的数量` |
| 节点元数据断言 | `Count` | `验证语义类型、来源等 Meta 字段` |
| 跨文件解析断言 | `Count` | `验证跨文件引用解析正确性` |

### 7.2 覆盖亮点

- 强调语义增强测试的优秀之处：
  - 关键调用链（main → func_call → vuln_child → vuln_parent）在 LSP 增强后的完整确认
  - 接口实现关系（VulnRunner → InterfaceImpl）的交叉验证
  - 跨文件引用解析的正确性验证
  - 多种 LSP 查询模式（hover/implementation/callHierarchy）的联合验证

### 7.3 覆盖不足

- 指出测试覆盖的薄弱环节：
  - 缺少大型项目的性能测试
  - 缺少 LSP 重连/超时等异常场景
  - 缺少增量 EnrichFile 测试
  - 缺少多仓库 RepoScopedProvider 测试

## 八、总结

### 8.1 总体评价

- 对 LSP 语义增强服务的整体表现进行总结评价，包括增强准确性、覆盖范围、性能等。

### 8.2 核心能力

- 列举 LSP Provider 已实现的语义增强功能：
  - 节点语义类型补充（textDocument/hover）
  - 接口实现关系发现（textDocument/implementation）
  - 调用链确认与新增（callHierarchy/incomingCalls + outgoingCalls）
  - 类型层级确认（typeHierarchy/supertypes + subtypes）
  - 引用确认（textDocument/references）
  - 定义降级（textDocument/definition，回退方案）

### 8.3 主要限制

- 总结 LSP Provider 当前存在的主要限制：
  - 依赖外部 LSP 进程，启动耗时
  - 某些 LSP 不支持 hierarchy 查询
  - 跨语言引用无法解析
  - 大型项目索引时间长

### 8.4 建议改进优先级

| 优先级 | 改进项 | 预期收益 |
| :------- | :------- | :--------- |
| `P0` | `高优先级改进项` | `预期收益描述` |
| `P1` | `中优先级改进项` | `预期收益描述` |

---

## 附录：Provider 支持能力矩阵

- 总结每种语言的 LSP Provider 支持的能力（hover/implementation/callHierarchy/typeHierarchy/references）。

| 语言 | LSP 命令 | Hover | Implementation | CallHierarchy | TypeHierarchy | References |
| :--- | :------- | :---- | :------------- | :------------ | :------------ | :--------- |
| Go | `gopls` | ✅ | ✅ | ✅ | ✅ | ✅ |
| TypeScript | `typescript-language-server` | ✅ | ✅ | ✅ | ✅ | ✅ |
| Python | `pyright-langserver` | ✅ | ✅ | ❌ | ❌ | ✅ |
| ... | ... | ... | ... | ... | ... | ... |

## 附录：LSP 增强流程

```
输入: parser 解析后的图 (memstore.Store) + 仓库根目录
                  │
                  ▼
    ┌─ Phase 1: textDocument/hover ──────────────┐
    │  为每个 enrichable 节点查询类型签名          │
    │  输出: Node.Meta["semantic_type"] 补充       │
    └─────────────────────────────────────────────┘
                  │
                  ▼
    ┌─ Phase 2: textDocument/implementation ─────┐
    │  为 interface 节点查询实现类                 │
    │  输出: EdgeImplements (新增/确认)            │
    └─────────────────────────────────────────────┘
                  │
                  ▼
    ┌─ Phase 3: callHierarchy ───────────────────┐
    │  为 function/method 查询调用链               │
    │  输出: EdgeCalls (新增/确认/剔除)            │
    └─────────────────────────────────────────────┘
                  │
                  ▼
    ┌─ Phase 4: typeHierarchy ───────────────────┐
    │  为 type/interface 查询类型层级               │
    │  输出: EdgeExtends, EdgeImplements (新增)    │
    └─────────────────────────────────────────────┘
                  │
                  ▼
    ┌─ Phase 4.5: definition fallback ───────────┐
    │  对不支持 hierarchy 的 LSP, 使用 def 降级    │
    │  输出: stub 边升级为确认边                    │
    └─────────────────────────────────────────────┘
                  │
                  ▼
    ┌─ Phase 5: textDocument/references ─────────┐
    │  对低置信边做引用确认                        │
    │  输出: 低置信边确认/剔除                     │
    └─────────────────────────────────────────────┘
                  │
                  ▼
    输出: EnrichResult { EdgesConfirmed, EdgesAdded, EdgesRefuted, ... }
```