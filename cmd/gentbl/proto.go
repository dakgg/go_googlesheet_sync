package main

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

const protoPkg = "tbl"

// uniqueCols dedups columns by Name, preserving order (mirrors toFlat's pMap).
func uniqueCols(cols []*Column) []*Column {
	seen := map[string]bool{}
	out := make([]*Column, 0, len(cols))
	for _, c := range cols {
		if seen[c.Name] {
			continue
		}
		seen[c.Name] = true
		out = append(out, c)
	}
	return out
}

func protoTypeEnum(t string) descriptorpb.FieldDescriptorProto_Type {
	switch t {
	case "int":
		return descriptorpb.FieldDescriptorProto_TYPE_INT32
	case "long":
		return descriptorpb.FieldDescriptorProto_TYPE_INT64
	case "float":
		return descriptorpb.FieldDescriptorProto_TYPE_FLOAT
	case "double":
		return descriptorpb.FieldDescriptorProto_TYPE_DOUBLE
	default:
		return descriptorpb.FieldDescriptorProto_TYPE_STRING
	}
}

func protoTypeName(t string) string {
	switch t {
	case "int":
		return "int32"
	case "long":
		return "int64"
	case "float":
		return "float"
	case "double":
		return "double"
	default:
		return "string"
	}
}

// serializeSheet builds a dynamic protobuf for the sheet and returns both the
// .proto schema text and the marshaled binary (one <Name> message holding
// repeated C<Name> rows).
func serializeSheet(s *Sheet) (protoText string, data []byte, err error) {
	cols := uniqueCols(s.Cols)

	fdp := buildFileDescriptor(s.Name, cols)
	fd, err := protodesc.NewFile(fdp, nil)
	if err != nil {
		return "", nil, fmt.Errorf("build descriptor for %s: %w", s.Name, err)
	}

	rowDesc := fd.Messages().ByName(protoreflect.Name("C" + s.Name))
	tableDesc := fd.Messages().ByName(protoreflect.Name(s.Name))
	tableMsg := dynamicpb.NewMessage(tableDesc)
	list := tableMsg.Mutable(tableDesc.Fields().ByName("Rows")).List()

	for _, row := range s.Rows {
		rowMsg := dynamicpb.NewMessage(rowDesc)
		for _, col := range cols {
			fd := rowDesc.Fields().ByName(protoreflect.Name(col.Name))
			if fd == nil {
				continue
			}
			raw, ok := row[col.Name]
			if !ok || raw == nil {
				continue
			}
			if col.IsArray {
				l := rowMsg.Mutable(fd).List()
				for _, el := range toAnySlice(raw) {
					l.Append(protoValue(col.Type, el))
				}
			} else {
				rowMsg.Set(fd, protoValue(col.Type, raw))
			}
		}
		list.Append(protoreflect.ValueOfMessage(rowMsg))
	}

	data, err = proto.Marshal(tableMsg)
	if err != nil {
		return "", nil, fmt.Errorf("marshal %s: %w", s.Name, err)
	}
	return buildProtoText(s.Name, cols), data, nil
}

func buildFileDescriptor(name string, cols []*Column) *descriptorpb.FileDescriptorProto {
	rowFields := make([]*descriptorpb.FieldDescriptorProto, len(cols))
	for i, col := range cols {
		fname := col.Name
		num := int32(i + 1)
		typ := protoTypeEnum(col.Type)
		label := descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL
		if col.IsArray {
			label = descriptorpb.FieldDescriptorProto_LABEL_REPEATED
		}
		rowFields[i] = &descriptorpb.FieldDescriptorProto{
			Name:   &fname,
			Number: &num,
			Type:   &typ,
			Label:  &label,
		}
	}

	rowMsgName := "C" + name
	rowsField := "Rows"
	rowsNum := int32(1)
	rowsType := descriptorpb.FieldDescriptorProto_TYPE_MESSAGE
	rowsLabel := descriptorpb.FieldDescriptorProto_LABEL_REPEATED
	rowsTypeName := "." + protoPkg + ".C" + name

	syntax := "proto3"
	fileName := strings.ToLower(name) + ".proto"
	pkg := protoPkg

	return &descriptorpb.FileDescriptorProto{
		Name:    &fileName,
		Syntax:  &syntax,
		Package: &pkg,
		MessageType: []*descriptorpb.DescriptorProto{
			{Name: &rowMsgName, Field: rowFields},
			{
				Name: &name,
				Field: []*descriptorpb.FieldDescriptorProto{{
					Name:     &rowsField,
					Number:   &rowsNum,
					Type:     &rowsType,
					Label:    &rowsLabel,
					TypeName: &rowsTypeName,
				}},
			},
		},
	}
}

func buildProtoText(name string, cols []*Column) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "syntax = \"proto3\";\n\npackage %s;\n\n", protoPkg)
	fmt.Fprintf(&sb, "message C%s {\n", name)
	for i, col := range cols {
		typ := protoTypeName(col.Type)
		if col.IsArray {
			typ = "repeated " + typ
		}
		fmt.Fprintf(&sb, "  %s %s = %d;\n", typ, col.Name, i+1)
	}
	fmt.Fprintf(&sb, "}\n\nmessage %s {\n  repeated C%s Rows = 1;\n}\n", name, name)
	return sb.String()
}

func protoValue(typ string, v any) protoreflect.Value {
	switch typ {
	case "int":
		return protoreflect.ValueOfInt32(int32(toInt64(v)))
	case "long":
		return protoreflect.ValueOfInt64(toInt64(v))
	case "float":
		return protoreflect.ValueOfFloat32(float32(toFloat64(v)))
	case "double":
		return protoreflect.ValueOfFloat64(toFloat64(v))
	default:
		return protoreflect.ValueOfString(fmt.Sprintf("%v", v))
	}
}

func toInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case float64:
		return int64(n)
	default:
		return 0
	}
}

func toFloat64(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	default:
		return 0
	}
}

func toAnySlice(v any) []any {
	if s, ok := v.([]any); ok {
		return s
	}
	return []any{v}
}
