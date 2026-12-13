// Package oracle incluye los scripts de la base de datos dentro del binario,
// así la imagen de Docker migra el esquema sin copiar archivos aparte.
package oracle

import (
	"embed"
	"io/fs"
)

//go:embed migraciones/*.sql
var migraciones embed.FS

//go:embed pruebas/*.sql
var pruebas embed.FS

// Migraciones devuelve los scripts versionados (V001__nombre.sql, ...).
func Migraciones() fs.FS {
	return subdirectorio(migraciones, "migraciones")
}

// Pruebas devuelve los paquetes de pruebas PL/SQL.
func Pruebas() fs.FS {
	return subdirectorio(pruebas, "pruebas")
}

func subdirectorio(origen embed.FS, nombre string) fs.FS {
	sub, err := fs.Sub(origen, nombre)
	if err != nil {
		// Solo falla si el nombre no es una ruta válida: es un error de programación.
		panic(err)
	}
	return sub
}
