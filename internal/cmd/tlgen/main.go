package main

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/xAmarnath/gogram/internal/cmd/tlgen/gen"
	"github.com/xAmarnath/gogram/internal/cmd/tlgen/tlparser"
)

const (
	tlLOC  = "../../../schemes/api.tl"
	desLOC = "../../../telegram/"
)

var (
	API_SOURCES = []string{
		"https://raw.githubusercontent.com/TGScheme/Schema/main/main_api.tl",
		"https://raw.githubusercontent.com/tdlib/td/refs/heads/master/td/generate/scheme/telegram_api.tl",

		//	"https://raw.githubusercontent.com/TGScheme/Schema/main/main_api.tl", "https://raw.githubusercontent.com/null-nick/TL-Schema/main/api.tl",
		"https://raw.githubusercontent.com/telegramdesktop/tdesktop/dev/Telegram/SourceFiles/mtproto/scheme/api.tl",
	}
)

const helpMsg = `welcome to gogram's TL generator (c) @amarnathcjd`

type AEQ struct {
	Force bool
	D     bool
	Gen   bool
}

func main() {
	log.SetPrefix("[TLGEN] ")
	log.SetFlags(log.Ltime | log.Lshortfile)
	log.Println("INFO: Starting TL generator")

	var aeq AEQ
	hasFlags := false
	tuiMode := false
	var source string
	sourceSet := false
	for i := 1; i < len(os.Args); i++ {
		arg := os.Args[i]
		if arg == "--codecs" {
			if err := gen.GenerateCodecs(desLOC); err != nil {
				log.Fatal(err)
			}
			return
		}
		if arg == "--help" || arg == "-h" {
			fmt.Println(helpMsg)
			fmt.Println("Usage\n  tlgen [--source tgscheme|tdlib|tdesktop] [--doc] [-f]\n  tlgen --gen [--doc]\n  tlgen --codecs\n  tlgen --tui\n  tlgen <schema> <output-directory>")
			return
		}
		if arg == "--source" || strings.HasPrefix(arg, "--source=") {
			if arg == "--source" {
				if i+1 >= len(os.Args) {
					fmt.Fprintln(os.Stderr, "--source requires tgscheme, tdlib or tdesktop")
					os.Exit(2)
				}
				i++
				source = os.Args[i]
			} else {
				source = strings.TrimPrefix(arg, "--source=")
			}
			sourceSet, hasFlags = true, true
			continue
		}
		if arg == "-f" {
			aeq.Force = true
			hasFlags = true
			log.Println("INFO: Force mode enabled")
		}

		if arg == "-d" || arg == "--doc" {
			aeq.D = true
			hasFlags = true
			log.Println("INFO: Documentation mode enabled")
		}

		if arg == "-g" || arg == "--gen" {
			aeq.Gen = true
			hasFlags = true
			log.Println("INFO: Generation mode enabled")
		}

		if arg == "-t" || arg == "--tui" {
			tuiMode = true
			hasFlags = true
		}
	}

	if sourceSet {
		selected, ok := map[string]string{
			"tgscheme": API_SOURCES[0],
			"tdlib":    API_SOURCES[1],
			"tdesktop": API_SOURCES[2],
		}[strings.ToLower(source)]
		if !ok {
			fmt.Fprintf(os.Stderr, "unknown schema source %q, choose tgscheme, tdlib or tdesktop\n", source)
			os.Exit(2)
		}
		if aeq.Gen {
			fmt.Fprintln(os.Stderr, "--source selects a remote schema, --gen uses the local schema")
			os.Exit(2)
		}
		API_SOURCES = []string{selected}
	}

	if tuiMode {
		startTUI()
		return
	}

	if len(os.Args) == 1 && !hasFlags {
		startWebUI()
		return
	}

	if len(os.Args) == 0 || len(os.Args) == 1 || len(os.Args) == 2 || aeq.D || aeq.Force || sourceSet {
		if aeq.Gen {
			log.Println("INFO: Starting generation from local schema file")
			if err := root(tlLOC, desLOC, aeq.D, getAPILayerFromFile(tlLOC)); err != nil {
				log.Printf("ERROR: Generation failed: %s\n", err)
				fmt.Fprintf(os.Stderr, "%s\n", err)
				os.Exit(1)
			} else {
				log.Println("INFO: Generation completed successfully")
				fmt.Println("Generation completed - Generated code in", desLOC)
			}
			return
		}

		log.Println("INFO: Checking for API updates")
		currentLocalAPIVersionFile := filepath.Join(desLOC, "const.go")
		currentLocalAPIVersion, err := os.ReadFile(currentLocalAPIVersionFile)
		if err != nil {
			log.Printf("ERROR: Failed to read local API version: %v\n", err)
			panic(err)
		}

		version := apiVersionPattern.FindSubmatch(currentLocalAPIVersion)
		if version == nil {
			log.Fatalf("ERROR: ApiVersion not found in %s", currentLocalAPIVersionFile)
		}
		llayer := string(version[1])
		log.Printf("INFO: Local API version: %s\n", llayer)

		remoteAPIVersion, rlayer, err := getSourceLAYER(llayer, aeq.Force)
		if err != nil {
			log.Printf("WARN: %v\n", err)
			fmt.Println(err)
			if aeq.Force {
				os.Exit(1)
			}
			return
		}

		if !strings.EqualFold(llayer, rlayer) || aeq.Force {
			log.Printf("INFO: Updating from layer %s to %s\n", llayer, rlayer)
			fmt.Println("Local API version is", llayer, "and remote API version is", rlayer)
			fmt.Println("Performing update")

			log.Println("INFO: Cleaning comments from remote schema")
			remoteAPIVersion = cleanComments(remoteAPIVersion)

			log.Printf("INFO: Writing updated schema to %s\n", tlLOC)
			file, err := os.OpenFile(tlLOC, os.O_RDWR|os.O_CREATE, 0600)
			if err != nil {
				log.Printf("ERROR: Failed to open schema file: %v\n", err)
				panic(err)
			}

			file.Truncate(0)
			file.Seek(0, 0)
			file.WriteString(string(remoteAPIVersion))

			log.Println("INFO: Generating code from updated schema")
			if err := root(tlLOC, desLOC, aeq.D, rlayer); err != nil {
				log.Printf("ERROR: Update generation failed: %s\n", err)
				fmt.Fprintf(os.Stderr, "%s\n", err)
				os.Exit(1)
			} else {
				log.Println("INFO: Update completed successfully")
				fmt.Println("Update completed - Generated code in", desLOC)
			}

		} else {
			log.Printf("INFO: No update required (local=%s, remote=%s)\n", llayer, rlayer)
			fmt.Println("Local API version is", llayer, "and remote API version is", rlayer)
			fmt.Println("No update required")
		}

		return
	}

	if len(os.Args) != 3 {
		fmt.Print(helpMsg)
		return
	}

	if err := root(os.Args[1], os.Args[2], aeq.D, getAPILayerFromFile(os.Args[1])); err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
		os.Exit(1)
	}
}

func getSourceLAYER(llayer string, force bool) ([]byte, string, error) {
	log.Printf("INFO: Checking remote API sources for updates (local layer: %s)\n", llayer)
	reg := regexp.MustCompile(`// LAYER \d+`)

	for _, source := range API_SOURCES {
		log.Printf("INFO: Checking source: %s\n", source)
		log.Printf("INFO: Checking source: %s\n", source)
		remoteAPIVersion, err := fetchSchema(context.Background(), source)
		if err != nil {
			return nil, "", err
		}

		rlayer := reg.FindString(string(remoteAPIVersion))
		rlayer = strings.TrimPrefix(rlayer, "// LAYER ")

		if rlayer == "" {
			// https://raw.githubusercontent.com/tdlib/td/refs/heads/master/td/telegram/Version.h
			// constexpr int32 MTPROTO_LAYER = 194;
			reg = regexp.MustCompile(`constexpr int32 MTPROTO_LAYER = \d+;`)
			versionH, err := fetchSchema(context.Background(), "https://raw.githubusercontent.com/tdlib/td/refs/heads/master/td/telegram/Version.h")
			if err != nil {
				return nil, "", err
			}

			rlayer = reg.FindString(string(versionH))
			rlayer = strings.TrimPrefix(rlayer, "constexpr int32 MTPROTO_LAYER = ")
			rlayer = strings.TrimSuffix(rlayer, ";")
		}

		if !strings.EqualFold(llayer, rlayer) || force {
			rlayer_int, err := strconv.Atoi(rlayer)
			if err != nil {
				return nil, "", err
			}

			llayer_int, err := strconv.Atoi(llayer)
			if err != nil {
				return nil, "", err
			}

			if rlayer_int > llayer_int || force {
				return remoteAPIVersion, rlayer, nil
			}
		} else {
			fmt.Println("Skipping (<=) ~ Source [", source, "] ("+rlayer+")")
			continue
		}

		return remoteAPIVersion, rlayer, fmt.Errorf("no update required (Local API version is %s and remote API (TDesktop) version is %s)", llayer, rlayer)
	}

	return nil, "", fmt.Errorf("no update required ~")
}

func root(tlfile, outdir string, d bool, rlayer string) error {
	startTime := time.Now()
	log.Printf("INFO: Reading schema file: %s\n", tlfile)
	b, err := os.ReadFile(tlfile)
	if err != nil {
		log.Printf("ERROR: Failed to read schema file: %v\n", err)
		return fmt.Errorf("read schema file: %w", err)
	}

	log.Println("INFO: Parsing TL schema")
	schema, err := tlparser.ParseSchema(string(b))
	if err != nil {
		log.Printf("ERROR: Failed to parse schema: %v\n", err)
		return fmt.Errorf("parse schema file: %w", err)
	}

	log.Printf("INFO: Creating generator (output dir: %s)\n", outdir)
	g, err := gen.NewGenerator(schema, "(c) @amarnathcjd", outdir)
	if err != nil {
		log.Printf("ERROR: Failed to create generator: %v\n", err)
		return err
	}

	log.Println("INFO: Generating code...")
	if err := g.Generate(d); err != nil {
		log.Printf("ERROR: Code generation failed: %+v\n", err)
		return fmt.Errorf("generate code: %w", err)
	}
	if err := gen.GenerateCodecs(outdir); err != nil {
		return err
	}

	if err := updateLayerMetadata(outdir, rlayer); err != nil {
		return fmt.Errorf("update layer metadata: %w", err)
	}

	log.Printf("INFO: Code generation completed in %v\n", time.Since(startTime))
	fmt.Println("Generated code in", outdir, "in", time.Since(startTime))
	return nil
}

var (
	schemaLayerPattern = regexp.MustCompile(`(?m)^// LAYER[ \t]+([0-9]+)[ \t\r]*$`)
	apiVersionPattern  = regexp.MustCompile(`(?m)^[ \t]*(?:const[ \t]+)?ApiVersion[ \t]*=[ \t]*([0-9]+)`)
	readmeLayerPattern = regexp.MustCompile(`(?m)^#### Current Layer - \*\*([0-9]+)\*\* \(Updated on [0-9]{4}-[0-9]{2}-[0-9]{2}\)`)
)

func getAPILayerFromFile(tlfile string) string {
	source, err := os.ReadFile(tlfile)
	if err == nil {
		if match := schemaLayerPattern.FindSubmatch(source); match != nil {
			return string(match[1])
		}
	}
	return "0"
}

func updateLayerMetadata(outdir, layer string) error {
	if layer == "0" {
		return nil
	}

	constPath := filepath.Join(outdir, "const.go")
	constSource, err := os.ReadFile(constPath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	version := apiVersionPattern.FindSubmatchIndex(constSource)
	if version == nil {
		return nil
	}

	if string(constSource[version[2]:version[3]]) != layer {
		updated := string(constSource[:version[2]]) + layer + string(constSource[version[3]:])
		if err := os.WriteFile(constPath, []byte(updated), 0600); err != nil {
			return err
		}
	}

	readmePath := filepath.Join(outdir, "..", "README.md")
	readme, err := os.ReadFile(readmePath)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	heading := readmeLayerPattern.FindSubmatchIndex(readme)
	if heading == nil || string(readme[heading[2]:heading[3]]) == layer {
		return nil
	}

	updated := string(readme[:heading[0]]) + "#### Current Layer - **" + layer +
		"** (Updated on " + time.Now().Format("2006-01-02") + ")" + string(readme[heading[1]:])
	return os.WriteFile(readmePath, []byte(updated), 0600)
}

func cleanComments(b []byte) []byte {
	re := regexp.MustCompile(`---types---\n\n(.+?)\n\n---types---`)
	b = re.ReplaceAll(b, []byte("$1\n\n---types---"))

	lines := strings.Split(string(b), "\n")

	for i := 0; i < 12; i++ {
		if strings.HasPrefix(lines[i], "//") {
			lines[i] = ""
		}
	}

	var clean []string

	var parsedManually bool

	for _, line := range lines {
		if strings.HasPrefix(line, "//") && !strings.Contains(line, "////") {
			if strings.Contains(line, "Not used") || strings.Contains(line, "Parsed manually") || strings.Contains(line, "https://") {
				if strings.Contains(line, "Parsed manually") {
					parsedManually = true
				}
				continue
			}
		} else if strings.Contains(line, "////") || strings.Contains(line, "{X:Type}") {
			continue
		}

		clean = append(clean, line)
	}

	// replace consecutive 2+ newlines with single newline

	b = []byte(strings.Join(clean, "\n"))
	lines = strings.Split(string(b), "\n")

	clean = []string{}
	for i := 0; i < len(lines); i++ {
		if i+1 < len(lines) && lines[i] == "" && lines[i+1] == "" {
			continue
		}

		clean = append(clean, lines[i])
	}

	b = []byte(strings.Join(clean, "\n"))

	// add some bytes to its start

	b = bytes.ReplaceAll(b, []byte(`accessPointRule#4679b65f phone_prefix_rules:string dc_id:int ips:vector<IpPort> = AccessPointRule;
help.configSimple#5a592a6c date:int expires:int rules:vector<AccessPointRule> = help.ConfigSimple;

inputPeerPhotoFileLocationLegacy#27d69997 flags:# big:flags.0?true peer:InputPeer volume_id:long local_id:int = InputFileLocation;
inputStickerSetThumbLegacy#dbaeae9 stickerset:InputStickerSet volume_id:long local_id:int = InputFileLocation;

---functions---

test.useConfigSimple = help.ConfigSimple;
test.parseInputAppEvent = InputAppEvent;

`), []byte(`null#56730bcc = Null;
true#3fedd339 = True;
accessPointRule#4679b65f phone_prefix_rules:string dc_id:int ips:Vector<IpPort> = AccessPointRule;
help.configSimple#5a592a6c date:int expires:int rules:Vector<AccessPointRule> = help.ConfigSimple;`))

	if parsedManually {

		clean = []string{`boolFalse#bc799737 = Bool;
boolTrue#997275b5 = Bool;
	
true#3fedd339 = True;
	
vector#1cb5c415 {t:Type} # [ t ] = Vector t;
	
error#c4b9f9bb code:int text:string = Error;
	
null#56730bcc = Null;`}
	} else {
		clean = []string{}
	}

	b = bytes.ReplaceAll(b, []byte(`vector<`), []byte(`Vector<`))
	b = bytes.ReplaceAll(b, []byte(`= Users;`), []byte(`= users.Users;`))

	clean = append(clean, string(b))

	return []byte(strings.Join(clean, "\n"))
}
