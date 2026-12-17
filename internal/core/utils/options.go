package utils

import (
	"database/sql"
	"reflect"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// WithOptions returns db able to store a mo.Option, as a pointer is stored: its value, or null for None. Without it
// the driver stores every mo.Option as {}, losing its value without an error.
func WithOptions(db *mongo.Database) *mongo.Database {
	return db.Client().Database(db.Name(), options.Database().SetRegistry(OptionRegistry()))
}

func OptionRegistry() *bson.Registry {
	registry := bson.NewRegistry()
	// Only mo.Option has these methods, whatever its type.
	option := reflect.TypeFor[interface {
		IsPresent() bool
		IsAbsent() bool
	}]()
	registry.RegisterInterfaceEncoder(option, bson.ValueEncoderFunc(encodeOption))
	registry.RegisterInterfaceDecoder(option, bson.ValueDecoderFunc(decodeOption))
	return registry
}

func encodeOption(ec bson.EncodeContext, w bson.ValueWriter, option reflect.Value) error {
	pointer := option.MethodByName("ToPointer").Call(nil)[0]
	encoder, err := ec.LookupEncoder(pointer.Type())
	if err != nil {
		return err
	}
	return encoder.EncodeValue(ec, w, pointer)
}

func decodeOption(dc bson.DecodeContext, r bson.ValueReader, option reflect.Value) error {
	pointer := reflect.New(option.MethodByName("ToPointer").Type().Out(0)).Elem()
	decoder, err := dc.LookupDecoder(pointer.Type())
	if err != nil {
		return err
	}
	if err := decoder.DecodeValue(dc, r, pointer); err != nil {
		return err
	}
	if pointer.IsNil() {
		option.SetZero()
		return nil
	}
	// Scan is the only way to set a mo.Option without knowing its type here.
	return option.Addr().Interface().(sql.Scanner).Scan(pointer.Elem().Interface())
}
