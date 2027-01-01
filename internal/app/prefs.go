package app

import "src.solsynth.dev/islandui/iuf/plugins/preferences"

func (preferencesStore) Get(key string, v any) bool  { return preferences.Get(key, v) }
func (preferencesStore) Set(key string, v any) error { return preferences.Set(key, v) }
func (preferencesStore) Delete(key string) error     { return preferences.Delete(key) }
