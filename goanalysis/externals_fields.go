package goanalysis

import "go/types"

type fieldOwner struct {
	importPath   string
	receiverType string
}

// declaringFieldReceiver finds a selected field's declaring named type through a package cache.
func declaringFieldReceiver(object types.Object, cache map[*types.Package]map[types.Object]fieldOwner) fieldOwner {
	field, ok := object.(*types.Var)
	if !ok || field.Pkg() == nil {
		return fieldOwner{}
	}
	owners, ok := cache[field.Pkg()]
	if !ok {
		owners = indexFieldOwners(field.Pkg())
		if cache != nil {
			cache[field.Pkg()] = owners
		}
	}
	return owners[object]
}

// indexFieldOwners indexes direct field declarations once for one package.
func indexFieldOwners(pkg *types.Package) map[types.Object]fieldOwner {
	owners := make(map[types.Object]fieldOwner)
	if pkg == nil {
		return owners
	}
	for _, name := range pkg.Scope().Names() {
		typeName, ok := pkg.Scope().Lookup(name).(*types.TypeName)
		if !ok || typeName.IsAlias() {
			continue
		}
		named, ok := typeName.Type().(*types.Named)
		if !ok {
			continue
		}
		structure, ok := named.Underlying().(*types.Struct)
		if !ok {
			continue
		}
		for index := 0; index < structure.NumFields(); index++ {
			owners[structure.Field(index)] = fieldOwner{importPath: pkg.Path(), receiverType: typeName.Name()}
		}
	}
	return owners
}
