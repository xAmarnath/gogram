// Copyright (c) 2025 @AmarnathCJD

package tl

import (
	"fmt"
	"maps"
	"reflect"
	"sync"
)

var (
	registryMu      sync.RWMutex
	objectByCrc     = make(map[uint32]reflect.Type)
	enumCrcs        = make(map[uint32]struct{})
	objectFactories = make(map[uint32]func() Object)
)

func lookupObjectType(crc uint32) (reflect.Type, bool) {
	registryMu.RLock()
	t, ok := objectByCrc[crc]
	registryMu.RUnlock()
	return t, ok
}

func RegisteredTypes() map[uint32]reflect.Type {
	registryMu.RLock()
	defer registryMu.RUnlock()
	out := make(map[uint32]reflect.Type, len(objectByCrc))
	maps.Copy(out, objectByCrc)
	return out
}

func isEnumCRC(crc uint32) bool {
	registryMu.RLock()
	_, ok := enumCrcs[crc]
	registryMu.RUnlock()
	return ok
}

func registerObject(o Object) {
	if o == nil {
		panic("object is nil")
	}
	objectByCrc[o.CRC()] = reflect.TypeOf(o)
	if factory, ok := o.(ObjectFactory); ok {
		objectFactories[o.CRC()] = factory.NewTLObject
	}
}

func registerEnum(o Object) {
	registerObject(o)
	enumCrcs[o.CRC()] = struct{}{}
}

func RegisterObjects(obs ...Object) {
	registryMu.Lock()
	defer registryMu.Unlock()
	for _, o := range obs {
		if val, found := objectByCrc[o.CRC()]; found {
			panic(fmt.Errorf("object with that crc already registered as %v: 0x%08x", val.String(), o.CRC()))
		}

		registerObject(o)
	}
}

func RegisterObject(o Object, customCRC uint32) {
	registryMu.Lock()
	defer registryMu.Unlock()
	if val, found := objectByCrc[customCRC]; found {
		panic(fmt.Errorf("object with that crc already registered as %v: 0x%08x", val.String(), customCRC))
	}
	objectByCrc[customCRC] = reflect.TypeOf(o)
	if factory, ok := o.(ObjectFactory); ok {
		objectFactories[customCRC] = factory.NewTLObject
	}
}

func RegisterEnums(enums ...Object) {
	registryMu.Lock()
	defer registryMu.Unlock()
	for _, e := range enums {
		if _, found := enumCrcs[e.CRC()]; found {
			panic(fmt.Errorf("enum with that crc already registered"))
		}

		registerEnum(e)
	}
}

func lookupObjectConstructor(crc uint32) (reflect.Type, func() Object, bool) {
	registryMu.RLock()
	t, ok := objectByCrc[crc]
	factory := objectFactories[crc]
	registryMu.RUnlock()
	return t, factory, ok
}
