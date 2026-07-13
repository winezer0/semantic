package scipclient

import (
	"encoding/json"
	"fmt"
	"os"
)

// protoReader 极简 protobuf 二进制解码器
// 仅实现 SCIP 协议所需的 Protobuf 子集逻辑，无需引入完整的 protobuf 第三方依赖
type protoReader struct {
	data []byte // 待解析的二进制数据
	pos  int    // 当前读取偏移位置
}

// hasMore 判断是否还有未读取的字节
func (r *protoReader) hasMore() bool {
	return r.pos < len(r.data)
}

// readVarint 读取 protobuf 变长整数（uvarint）
func (r *protoReader) readVarint() (uint64, error) {
	if r.pos >= len(r.data) {
		return 0, fmt.Errorf("unexpected EOF")
	}

	var val uint64
	var shift uint
	for {
		if r.pos >= len(r.data) {
			return 0, fmt.Errorf("unexpected EOF")
		}
		b := r.data[r.pos]
		r.pos++
		val |= uint64(b&0x7F) << shift
		if b < 0x80 {
			break
		}
		shift += 7
		if shift >= 64 {
			return 0, fmt.Errorf("varint too long")
		}
	}
	return val, nil
}

// readTag 读取字段标识：解析出字段编号 fieldNum + 编码类型 wireType
func (r *protoReader) readTag() (fieldNum int, wireType int, err error) {
	v, err := r.readVarint()
	if err != nil {
		return 0, 0, err
	}
	fieldNum = int(v >> 3)
	wireType = int(v & 0x7)
	return fieldNum, wireType, nil
}

// readBytes 读取长度前缀类型（wire type 2）的二进制数据块
func (r *protoReader) readBytes(wireType int) ([]byte, error) {
	if wireType != 2 {
		return nil, fmt.Errorf("expected wire type 2 (length-delimited), got %d", wireType)
	}
	length, err := r.readVarint()
	if err != nil {
		return nil, err
	}
	if r.pos+int(length) > len(r.data) {
		return nil, fmt.Errorf("unexpected EOF")
	}
	data := r.data[r.pos : r.pos+int(length)]
	r.pos += int(length)
	return data, nil
}

// readString 读取长度前缀类型并转为字符串
func (r *protoReader) readString(wireType int) (string, error) {
	data, err := r.readBytes(wireType)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// skipField 根据wireType跳过整个字段，用于忽略不关心的字段
func (r *protoReader) skipField(wireType int) error {
	switch wireType {
	case 0: // varint
		_, err := r.readVarint()
		return err
	case 1: // 64-bit
		if r.pos+8 > len(r.data) {
			return fmt.Errorf("unexpected EOF")
		}
		r.pos += 8
		return nil
	case 2: // length-delimited
		length, err := r.readVarint()
		if err != nil {
			return err
		}
		if r.pos+int(length) > len(r.data) {
			return fmt.Errorf("unexpected EOF")
		}
		r.pos += int(length)
		return nil
	case 5: // 32-bit
		if r.pos+4 > len(r.data) {
			return fmt.Errorf("unexpected EOF")
		}
		r.pos += 4
		return nil
	default:
		return fmt.Errorf("unknown wire type %d", wireType)
	}
}

// ParseSCIPFile 读取并解析SCIP索引文件，
// 兼容两种格式：JSON测试格式、标准Protobuf二进制SCIP
//
// 为简化单元测试，额外支持JSON序列化格式；生产标准SCIP为Protobuf二进制。
// 生产环境标准方案：基于官方scip proto schema生成代码解析二进制文件。
func ParseSCIPFile(path string) (*SCIPIndex, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	// 优先尝试 JSON 格式（兼容测试与开发场景）。
	var index SCIPIndex
	if err := json.Unmarshal(data, &index); err == nil && len(index.Documents) > 0 {
		return &index, nil
	}

	// 回退到 protobuf 二进制解码。
	idx, err := DecodeSCIPProtobuf(data)
	if err != nil {
		return nil, fmt.Errorf("failed to parse SCIP file (tried JSON and protobuf): %w", err)
	}
	return idx, nil
}

// DecodeSCIPProtobuf 将SCIP二进制字节解析为内部SCIPIndex结构体。
//
// SCIP底层Protobuf Schema拓扑（仅列本实现关注的字段，按新版 SCIP 协议）：
//
//	顶层 Index 消息：field 1 = Metadata（跳过），field 2 = Document[]，field 3 = ExternalSymbol[]
//	Document 消息：field 1 = relative_path，field 2 = Occurrence[]，field 3 = SymbolInformation[]
//	Occurrence 消息：field 1 = range（packed repeated int32），field 2 = symbol，field 3 = symbol_roles
//	SymbolInformation 消息：field 1 = symbol，field 3 = documentation[]，field 4 = Relationship[]
//	Relationship 消息：field 1 = symbol，field 2 = is_implementation，field 3 = is_reference，field 4 = is_type_definition
func DecodeSCIPProtobuf(data []byte) (*SCIPIndex, error) {
	index := &SCIPIndex{}

	reader := &protoReader{data: data}
	for reader.hasMore() {
		fieldNum, wireType, err := reader.readTag()
		if err != nil {
			return nil, err
		}

		switch fieldNum {
		case 1: // Metadata — 跳过
			if err := reader.skipField(wireType); err != nil {
				return nil, err
			}
		case 2: // Document
			docData, err := reader.readBytes(wireType)
			if err != nil {
				return nil, err
			}
			doc, err := decodeSCIPDocument(docData)
			if err != nil {
				return nil, err
			}
			index.Documents = append(index.Documents, *doc)
		case 3: // ExternalSymbol
			symData, err := reader.readBytes(wireType)
			if err != nil {
				return nil, err
			}
			sym, err := decodeSCIPSymbolInfo(symData)
			if err != nil {
				return nil, err
			}
			index.ExternalSymbols = append(index.ExternalSymbols, *sym)
		default:
			if err := reader.skipField(wireType); err != nil {
				return nil, err
			}
		}
	}

	return index, nil
}

// decodeSCIPDocument 解析单个Document嵌套消息二进制
//
// SCIP Document protobuf schema：
//
//	field 1 = relative_path (string)
//	field 2 = occurrence[] (repeated message)
//	field 3 = symbol_information[] (repeated message)
//	field 4 = language (string) — 非路径！
func decodeSCIPDocument(data []byte) (*SCIPDocument, error) {
	doc := &SCIPDocument{}
	reader := &protoReader{data: data}

	for reader.hasMore() {
		fieldNum, wireType, err := reader.readTag()
		if err != nil {
			return nil, err
		}

		switch fieldNum {
		case 1: // relative_path（string）— 注意：SCIP 新版本使用 field 1
			s, err := reader.readString(wireType)
			if err != nil {
				return nil, err
			}
			doc.RelativePath = s
		case 2: // occurrence（message）
			occData, err := reader.readBytes(wireType)
			if err != nil {
				return nil, err
			}
			occ, err := decodeSCIPOccurrence(occData)
			if err != nil {
				return nil, err
			}
			doc.Occurrences = append(doc.Occurrences, *occ)
		case 3: // symbol（SymbolInformation message）
			symData, err := reader.readBytes(wireType)
			if err != nil {
				return nil, err
			}
			sym, err := decodeSCIPSymbolInfo(symData)
			if err != nil {
				return nil, err
			}
			doc.Symbols = append(doc.Symbols, *sym)
		default:
			if err := reader.skipField(wireType); err != nil {
				return nil, err
			}
		}
	}

	return doc, nil
}

// decodeSCIPOccurrence 解析单个符号出现位点Occurrence二进制
func decodeSCIPOccurrence(data []byte) (*SCIPOccurrence, error) {
	occ := &SCIPOccurrence{}
	reader := &protoReader{data: data}

	for reader.hasMore() {
		fieldNum, wireType, err := reader.readTag()
		if err != nil {
			return nil, err
		}

		switch fieldNum {
		case 1: // range（repeated int32, packed）
			if wireType == 2 { // length-delimited（packed 编码）
				rangeData, err := reader.readBytes(wireType)
				if err != nil {
					return nil, err
				}
				rr := &protoReader{data: rangeData}
				for rr.hasMore() {
					v, err := rr.readVarint()
					if err != nil {
						return nil, err
					}
					occ.Range = append(occ.Range, int32(v))
				}
			} else { // varint（non-packed, repeated）
				v, err := reader.readVarint()
				if err != nil {
					return nil, err
				}
				occ.Range = append(occ.Range, int32(v))
			}
		case 2: // symbol（string）
			s, err := reader.readString(wireType)
			if err != nil {
				return nil, err
			}
			occ.Symbol = s
		case 3: // symbol_roles（int32）
			v, err := reader.readVarint()
			if err != nil {
				return nil, err
			}
			occ.SymbolRoles = int32(v)
		default:
			if err := reader.skipField(wireType); err != nil {
				return nil, err
			}
		}
	}

	return occ, nil
}

// decodeSCIPSymbolInfo 解析符号元数据SymbolInformation二进制
func decodeSCIPSymbolInfo(data []byte) (*SCIPSymbolInfo, error) {
	sym := &SCIPSymbolInfo{}
	reader := &protoReader{data: data}

	for reader.hasMore() {
		fieldNum, wireType, err := reader.readTag()
		if err != nil {
			return nil, err
		}

		switch fieldNum {
		case 1: // symbol（string）
			s, err := reader.readString(wireType)
			if err != nil {
				return nil, err
			}
			sym.Symbol = s
		case 3: // documentation（repeated string）
			s, err := reader.readString(wireType)
			if err != nil {
				return nil, err
			}
			sym.Documentation = append(sym.Documentation, s)
		case 4: // relationship（message）
			relData, err := reader.readBytes(wireType)
			if err != nil {
				return nil, err
			}
			rel, err := decodeSCIPRelationship(relData)
			if err != nil {
				return nil, err
			}
			sym.Relationships = append(sym.Relationships, *rel)
		default:
			if err := reader.skipField(wireType); err != nil {
				return nil, err
			}
		}
	}

	return sym, nil
}

// decodeSCIPRelationship 解析符号关联关系Relationship二进制
func decodeSCIPRelationship(data []byte) (*SCIPRelationship, error) {
	rel := &SCIPRelationship{}
	reader := &protoReader{data: data}

	for reader.hasMore() {
		fieldNum, wireType, err := reader.readTag()
		if err != nil {
			return nil, err
		}

		switch fieldNum {
		case 1: // symbol（string）
			s, err := reader.readString(wireType)
			if err != nil {
				return nil, err
			}
			rel.Symbol = s
		case 2: // is_implementation（bool）
			v, err := reader.readVarint()
			if err != nil {
				return nil, err
			}
			rel.IsImplementation = v != 0
		case 3: // is_reference（bool）
			v, err := reader.readVarint()
			if err != nil {
				return nil, err
			}
			rel.IsReference = v != 0
		case 4: // is_type_definition（bool）
			v, err := reader.readVarint()
			if err != nil {
				return nil, err
			}
			rel.IsTypeDefinition = v != 0
		default:
			if err := reader.skipField(wireType); err != nil {
				return nil, err
			}
		}
	}

	return rel, nil
}

// ParseSCIPIndexFromReader 从 io.Reader 解析 SCIP 索引数据。
// 相比 ParseSCIPFile（基于文件路径），此函数适合从 HTTP 响应、管道等来源解析。
func ParseSCIPIndexFromReader(data []byte) (*SCIPIndex, error) {
	var index SCIPIndex
	if err := json.Unmarshal(data, &index); err == nil && len(index.Documents) > 0 {
		return &index, nil
	}
	idx, err := DecodeSCIPProtobuf(data)
	if err != nil {
		return nil, fmt.Errorf("failed to parse SCIP data (tried JSON and protobuf): %w", err)
	}
	return idx, nil
}
