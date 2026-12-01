package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/jamesread/golure/pkg/dirs"
	log "github.com/sirupsen/logrus"
)

type LanguageFilev1 struct {
	SchemaVersion yaml.Node         `json:"schemaVersion" yaml:"schemaVersion"`
	Translations  map[string]string `json:"translations" yaml:"translations"`
}

type CombinedTranslationsOutput struct {
	Comment  string                       `json:"_comment"`
	Messages map[string]map[string]string `json:"messages"`
}

func main() {
	combinedContent, err := getCombinedLanguageContent()
	if err != nil {
		log.Fatalf("Error loading language files: %v", err)
	}

	sortedContent := sortTranslations(combinedContent)

	err = writeTranslationFiles(sortedContent.Messages)
	if err != nil {
		log.Fatalf("Error writing language content: %v", err)
	}
}

func writeTranslationFiles(messages map[string]map[string]string) error {
	err := os.RemoveAll("generated")
	if err != nil {
		return err
	}

	err = os.Mkdir("generated", 0o755)
	if err != nil {
		return err
	}

	for languageName, translations := range messages {
		err = writeTranslationFile(languageName, translations)
		if err != nil {
			return err
		}
	}

	log.Infof("Language content saved to generated/")

	return nil
}

func writeTranslationFile(languageName string, translations map[string]string) error {
	jsonData, err := json.MarshalIndent(translations, "", "    ")
	if err != nil {
		return err
	}

	jsonData = append(jsonData, '\n')
	filename := filepath.Join("generated", languageName+".json")

	return os.WriteFile(filename, jsonData, 0o644)
}

// sortTranslations creates a new structure with sorted keys for deterministic output.
func sortTranslations(input *CombinedTranslationsOutput) *CombinedTranslationsOutput {
	sorted := &CombinedTranslationsOutput{
		Comment:  input.Comment,
		Messages: make(map[string]map[string]string),
	}

	// Sort language names
	langNames := make([]string, 0, len(input.Messages))
	for langName := range input.Messages {
		langNames = append(langNames, langName)
	}
	sort.Strings(langNames)

	// For each language, sort the translation keys
	for _, langName := range langNames {
		translations := input.Messages[langName]
		sortedTranslations := make(map[string]string)

		keys := make([]string, 0, len(translations))
		for key := range translations {
			keys = append(keys, key)
		}
		sort.Strings(keys)

		for _, key := range keys {
			sortedTranslations[key] = translations[key]
		}

		sorted.Messages[langName] = sortedTranslations
	}

	return sorted
}

func getLanguageDir() string {
	dirsToSearch := []string{
		"../lang",
		"../../../../lang/", // Relative to this file, for unit tests
		"/app/lang/",
	}

	dir, _ := dirs.GetFirstExistingDirectory("lang", dirsToSearch)

	return dir
}

func getCombinedLanguageContent() (*CombinedTranslationsOutput, error) {
	output := &CombinedTranslationsOutput{
		Comment:  "This file is generated. Please re-generate this file using 'make' when you update a translation.",
		Messages: make(map[string]map[string]string),
	}

	languageDir := getLanguageDir()

	files, err := os.ReadDir(languageDir)
	if err != nil {
		return nil, fmt.Errorf("reading language directory %s: %w", languageDir, err)
	}

	for _, file := range filterLanguageFiles(files) {
		languageName := strings.TrimSuffix(file.Name(), ".yaml")

		translations, err := loadLanguageFile(filepath.Join(languageDir, file.Name()))
		if err != nil {
			return nil, err
		}

		output.Messages[languageName] = translations
	}

	return output, validateTranslations(output)
}

func loadLanguageFile(fullPath string) (map[string]string, error) {
	log.Infof("Loading language file: %s", fullPath)

	content, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, fmt.Errorf("reading language file %s: %w", fullPath, err)
	}

	var yamlData LanguageFilev1

	err = yaml.Unmarshal(content, &yamlData)
	if err != nil {
		return nil, fmt.Errorf("parsing language file %s: %w", fullPath, err)
	}

	err = validateSchemaVersion(&yamlData.SchemaVersion)
	if err != nil {
		return nil, fmt.Errorf("language file %s: %w", fullPath, err)
	}

	if len(yamlData.Translations) == 0 {
		return nil, fmt.Errorf("language file %s has no translations", fullPath)
	}

	return yamlData.Translations, nil
}

// validateSchemaVersion checks the raw YAML scalar, because decoding straight
// into an int silently truncates values such as 1.5 to 1.
func validateSchemaVersion(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!int" || node.Value != "1" {
		return fmt.Errorf("schemaVersion is %q, expected 1", node.Value)
	}

	return nil
}

// getReferenceKeys returns the keys from the "en" translation as the reference set.
func getReferenceKeys(messages map[string]map[string]string) map[string]bool {
	enTranslations, exists := messages["en"]
	if !exists {
		return nil
	}

	referenceKeys := make(map[string]bool, len(enTranslations))
	for key := range enTranslations {
		referenceKeys[key] = true
	}
	return referenceKeys
}

// findMissingKeys returns the keys that are in referenceKeys but not in translations.
func findMissingKeys(referenceKeys map[string]bool, translations map[string]string) []string {
	missing := make([]string, 0)
	for key := range referenceKeys {
		if _, exists := translations[key]; !exists {
			missing = append(missing, key)
		}
	}
	return missing
}

// findExtraKeys returns the keys that are in translations but not in referenceKeys.
func findExtraKeys(referenceKeys map[string]bool, translations map[string]string) []string {
	extra := make([]string, 0)
	for key := range translations {
		if !referenceKeys[key] {
			extra = append(extra, key)
		}
	}
	return extra
}

// validateTranslations checks all translations against the "en" reference.
// Missing keys are only warnings, so that new English strings can be merged
// before every language has been translated. Extra keys are errors, as they
// are usually typos and are never displayed.
func validateTranslations(output *CombinedTranslationsOutput) error {
	referenceKeys := getReferenceKeys(output.Messages)
	if referenceKeys == nil {
		return errors.New("no 'en' translation found to validate against")
	}

	invalidLanguages := make([]string, 0)

	for langName, translations := range output.Messages {
		if !checkLanguageKeys(langName, referenceKeys, translations) {
			invalidLanguages = append(invalidLanguages, langName)
		}
	}

	if len(invalidLanguages) > 0 {
		sort.Strings(invalidLanguages)
		return fmt.Errorf("translations with keys that are not in 'en': %v", invalidLanguages)
	}

	return nil
}

func checkLanguageKeys(langName string, referenceKeys map[string]bool, translations map[string]string) bool {
	missing := findMissingKeys(referenceKeys, translations)
	if len(missing) > 0 {
		log.Warnf("Translation '%s' is missing %d key(s): %v", langName, len(missing), missing)
	}

	extra := findExtraKeys(referenceKeys, translations)
	if len(extra) > 0 {
		log.Errorf("Translation '%s' has %d extra key(s) not in 'en': %v", langName, len(extra), extra)
		return false
	}

	return true
}

func filterLanguageFiles(files []os.DirEntry) []os.DirEntry {
	ret := make([]os.DirEntry, 0)

	for _, file := range files {
		if file.IsDir() {
			continue
		}

		if !strings.HasSuffix(file.Name(), ".yaml") {
			continue
		}

		ret = append(ret, file)
	}

	return ret
}
