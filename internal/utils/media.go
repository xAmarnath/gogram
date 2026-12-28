package utils

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
)

type MP4Info struct {
	Duration  int64
	Width     uint32
	Height    uint32
	Timescale uint32
}

type MKVInfo struct {
	Duration float64
	Width    uint32
	Height   uint32
}

type AudioInfo struct {
	Duration   int64
	Bitrate    uint32
	Channels   uint32
	SampleRate uint32
}

func ParseMP4(filename string) (*MP4Info, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info := &MP4Info{}

	moovBox, err := findBox(f, "moov")
	if err != nil {
		return nil, fmt.Errorf("moov box not found: %w", err)
	}

	mvhdBox, err := findBoxInBox(f, moovBox, "mvhd")
	if err == nil {
		if err := parseMvhd(f, mvhdBox, info); err != nil {
			return nil, fmt.Errorf("failed to parse mvhd: %w", err)
		}
	} else if !errors.Is(err, errBoxNotFound) {
		return nil, err
	}

	trakBox, err := findBoxInBox(f, moovBox, "trak")
	if err == nil {
		tkhdBox, err := findBoxInBox(f, trakBox, "tkhd")
		if err == nil {
			if err := parseTkhd(f, tkhdBox, info); err != nil {
				return nil, fmt.Errorf("failed to parse tkhd: %w", err)
			}
		} else if !errors.Is(err, errBoxNotFound) {
			return nil, err
		}
	} else if !errors.Is(err, errBoxNotFound) {
		return nil, err
	}

	if info.Timescale > 0 {
		info.Duration = (info.Duration * 1000) / int64(info.Timescale)
	}

	return info, nil
}

var errBoxNotFound = errors.New("box not found")
var errEBMLElementNotFound = errors.New("EBML element not found")

type boxInfo struct {
	offset     uint64
	size       uint64
	headerSize uint64
	boxType    string
}

func mediaRangeEnd(r io.ReadSeeker, start, size uint64) (uint64, error) {
	pos, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, err
	}
	end, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if _, err := r.Seek(pos, io.SeekStart); err != nil {
		return 0, err
	}
	if end < 0 || start > uint64(end) || size > uint64(end)-start {
		return 0, io.ErrUnexpectedEOF
	}
	return start + size, nil
}

func findBox(r io.ReadSeeker, targetType string) (*boxInfo, error) {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	for {
		box, err := readBoxHeader(r)
		if err == io.EOF {
			return nil, errBoxNotFound
		}
		if err != nil {
			return nil, err
		}
		if box.boxType == targetType {
			return box, nil
		}
		if _, err := r.Seek(int64(box.offset+box.size), io.SeekStart); err != nil {
			return nil, err
		}
	}
}

func findBoxInBox(r io.ReadSeeker, parent *boxInfo, targetType string) (*boxInfo, error) {
	parentEnd, err := mediaRangeEnd(r, parent.offset, parent.size)
	if err != nil {
		return nil, err
	}
	if parent.headerSize < 8 || parent.headerSize > parent.size {
		return nil, errors.New("invalid box header size")
	}
	if _, err := r.Seek(int64(parent.offset+parent.headerSize), io.SeekStart); err != nil {
		return nil, err
	}
	for {
		pos, err := r.Seek(0, io.SeekCurrent)
		if err != nil {
			return nil, err
		}
		if uint64(pos) == parentEnd {
			return nil, errBoxNotFound
		}
		if pos < 0 || uint64(pos) > parentEnd || parentEnd-uint64(pos) < 8 {
			return nil, io.ErrUnexpectedEOF
		}
		box, err := readBoxHeader(r)
		if err != nil {
			return nil, err
		}
		if box.size > parentEnd-box.offset {
			return nil, io.ErrUnexpectedEOF
		}
		if box.boxType == targetType {
			return box, nil
		}
		if _, err := r.Seek(int64(box.offset+box.size), io.SeekStart); err != nil {
			return nil, err
		}
	}
}

func readBoxHeader(r io.ReadSeeker) (*boxInfo, error) {
	offset, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, err
	}
	if offset < 0 {
		return nil, errors.New("negative box offset")
	}
	var header [8]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	size := uint64(binary.BigEndian.Uint32(header[:4]))
	headerSize := uint64(8)
	if size == 1 {
		var extended [8]byte
		if _, err := io.ReadFull(r, extended[:]); err != nil {
			return nil, err
		}
		size = binary.BigEndian.Uint64(extended[:])
		headerSize = 16
	} else if size == 0 {
		pos, err := r.Seek(0, io.SeekCurrent)
		if err != nil {
			return nil, err
		}
		end, err := r.Seek(0, io.SeekEnd)
		if err != nil {
			return nil, err
		}
		if _, err := r.Seek(pos, io.SeekStart); err != nil {
			return nil, err
		}
		if end < offset {
			return nil, io.ErrUnexpectedEOF
		}
		size = uint64(end - offset)
	}
	if size < headerSize {
		return nil, errors.New("box size is smaller than its header")
	}
	if _, err := mediaRangeEnd(r, uint64(offset), size); err != nil {
		return nil, err
	}
	return &boxInfo{offset: uint64(offset), size: size, headerSize: headerSize, boxType: string(header[4:])}, nil
}

func parseMvhd(r io.ReadSeeker, box *boxInfo, info *MP4Info) error {
	if box.headerSize < 8 || box.headerSize > box.size {
		return errors.New("invalid box header size")
	}
	if _, err := r.Seek(int64(box.offset+box.headerSize), io.SeekStart); err != nil {
		return err
	}
	payload := io.LimitReader(r, int64(box.size-box.headerSize))
	versionFlags := make([]byte, 4)
	if _, err := io.ReadFull(payload, versionFlags); err != nil {
		return err
	}
	version := versionFlags[0]
	switch version {
	case 0:
		skip := make([]byte, 8)
		if _, err := io.ReadFull(payload, skip); err != nil {
			return err
		}
		timescaleBuf := make([]byte, 4)
		if _, err := io.ReadFull(payload, timescaleBuf); err != nil {
			return err
		}
		info.Timescale = binary.BigEndian.Uint32(timescaleBuf)
		durationBuf := make([]byte, 4)
		if _, err := io.ReadFull(payload, durationBuf); err != nil {
			return err
		}
		info.Duration = int64(binary.BigEndian.Uint32(durationBuf))
	case 1:
		skip := make([]byte, 16)
		if _, err := io.ReadFull(payload, skip); err != nil {
			return err
		}
		timescaleBuf := make([]byte, 4)
		if _, err := io.ReadFull(payload, timescaleBuf); err != nil {
			return err
		}
		info.Timescale = binary.BigEndian.Uint32(timescaleBuf)
		durationBuf := make([]byte, 8)
		if _, err := io.ReadFull(payload, durationBuf); err != nil {
			return err
		}
		info.Duration = int64(binary.BigEndian.Uint64(durationBuf))
	}
	return nil
}

func parseTkhd(r io.ReadSeeker, box *boxInfo, info *MP4Info) error {
	if box.headerSize < 8 || box.headerSize > box.size {
		return errors.New("invalid box header size")
	}
	if _, err := r.Seek(int64(box.offset+box.headerSize), io.SeekStart); err != nil {
		return err
	}
	payload := io.LimitReader(r, int64(box.size-box.headerSize))
	versionFlags := make([]byte, 4)
	if _, err := io.ReadFull(payload, versionFlags); err != nil {
		return err
	}
	version := versionFlags[0]
	var skipBytes int
	if version == 0 {
		skipBytes = 20
	} else {
		skipBytes = 32
	}
	skipBytes += 52
	skip := make([]byte, skipBytes)
	if _, err := io.ReadFull(payload, skip); err != nil {
		return err
	}
	widthBuf := make([]byte, 4)
	if _, err := io.ReadFull(payload, widthBuf); err != nil {
		return err
	}
	widthFixed := binary.BigEndian.Uint32(widthBuf)
	info.Width = widthFixed >> 16
	heightBuf := make([]byte, 4)
	if _, err := io.ReadFull(payload, heightBuf); err != nil {
		return err
	}
	heightFixed := binary.BigEndian.Uint32(heightBuf)
	info.Height = heightFixed >> 16
	return nil
}

const (
	idEBML          = 0x1A45DFA3
	idSegment       = 0x18538067
	idInfo          = 0x1549A966
	idTimecodeScale = 0x2AD7B1
	idDuration      = 0x4489
	idTracks        = 0x1654AE6B
	idTrackEntry    = 0xAE
	idTrackType     = 0x83
	idVideo         = 0xE0
	idPixelWidth    = 0xB0
	idPixelHeight   = 0xBA
)

func ParseMKV(filename string) (*MKVInfo, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info := &MKVInfo{}

	if err := verifyEBMLHeader(f); err != nil {
		return nil, fmt.Errorf("invalid MKV file: %w", err)
	}

	segmentDataOffset, segmentSize, err := findEBMLElementData(f, idSegment)
	if err != nil {
		return nil, fmt.Errorf("segment not found: %w", err)
	}

	if err := parseMKVInfo(f, segmentDataOffset, segmentSize, info); err != nil && !errors.Is(err, errEBMLElementNotFound) {
		return nil, fmt.Errorf("failed to parse info: %w", err)
	}

	if err := parseMKVTracks(f, segmentDataOffset, segmentSize, info); err != nil {
		return nil, fmt.Errorf("failed to parse tracks: %w", err)
	}

	return info, nil
}

func verifyEBMLHeader(r io.ReadSeeker) error {
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return err
	}
	elementID, _, err := readEBMLElementHeader(r)
	if err != nil {
		return err
	}
	if elementID != idEBML {
		return errors.New("not a valid EBML file")
	}
	return nil
}

func findEBMLElementData(r io.ReadSeeker, targetID uint32) (uint64, uint64, error) {
	end, err := r.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, 0, err
	}
	if end < 0 {
		return 0, 0, io.ErrUnexpectedEOF
	}
	return findEBMLElementInRange(r, 0, uint64(end), targetID)
}

func findEBMLElementInRange(r io.ReadSeeker, startOffset, rangeSize uint64, targetID uint32) (uint64, uint64, error) {
	endOffset, err := mediaRangeEnd(r, startOffset, rangeSize)
	if err != nil {
		return 0, 0, err
	}
	if _, err := r.Seek(int64(startOffset), io.SeekStart); err != nil {
		return 0, 0, err
	}
	for {
		elementID, size, err := readEBMLElementWithin(r, endOffset)
		if err == io.EOF {
			return 0, 0, errEBMLElementNotFound
		}
		if err != nil {
			return 0, 0, err
		}
		dataOffset, err := r.Seek(0, io.SeekCurrent)
		if err != nil {
			return 0, 0, err
		}
		if elementID == targetID {
			return uint64(dataOffset), size, nil
		}
		if _, err := r.Seek(int64(size), io.SeekCurrent); err != nil {
			return 0, 0, err
		}
	}
}

func readEBMLElementWithin(r io.ReadSeeker, end uint64) (uint32, uint64, error) {
	pos, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, 0, err
	}
	if pos < 0 || end > math.MaxInt64 || uint64(pos) > end {
		return 0, 0, io.ErrUnexpectedEOF
	}
	if uint64(pos) == end {
		return 0, 0, io.EOF
	}
	id, size, err := readEBMLElementHeader(io.LimitReader(r, int64(end)-pos))
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	if err != nil {
		return 0, 0, err
	}
	pos, err = r.Seek(0, io.SeekCurrent)
	if err != nil {
		return 0, 0, err
	}
	if size == math.MaxUint64 {
		if id != idSegment && id != 0x1F43B675 {
			return 0, 0, errors.New("unknown size on unsupported EBML element")
		}
		size = end - uint64(pos)
	}
	if size > end-uint64(pos) {
		return 0, 0, io.ErrUnexpectedEOF
	}
	return id, size, nil
}

func readEBMLElementHeader(r io.Reader) (uint32, uint64, error) {
	idByte, err := readByte(r)
	if err != nil {
		return 0, 0, err
	}
	var elementID uint32
	var idSize int
	if idByte&0x80 != 0 {
		idSize = 1
		elementID = uint32(idByte)
	} else if idByte&0x40 != 0 {
		idSize = 2
		elementID = uint32(idByte)
	} else if idByte&0x20 != 0 {
		idSize = 3
		elementID = uint32(idByte)
	} else if idByte&0x10 != 0 {
		idSize = 4
		elementID = uint32(idByte)
	} else {
		return 0, 0, errors.New("invalid EBML element ID")
	}
	for i := 1; i < idSize; i++ {
		b, err := readByte(r)
		if err != nil {
			return 0, 0, err
		}
		elementID = (elementID << 8) | uint32(b)
	}
	sizeByte, err := readByte(r)
	if err != nil {
		return 0, 0, err
	}
	var size uint64
	var sizeLength int
	switch {
	case sizeByte&0x80 != 0:
		sizeLength, size = 1, uint64(sizeByte&0x7F)
	case sizeByte&0x40 != 0:
		sizeLength, size = 2, uint64(sizeByte&0x3F)
	case sizeByte&0x20 != 0:
		sizeLength, size = 3, uint64(sizeByte&0x1F)
	case sizeByte&0x10 != 0:
		sizeLength, size = 4, uint64(sizeByte&0x0F)
	case sizeByte&0x08 != 0:
		sizeLength, size = 5, uint64(sizeByte&0x07)
	case sizeByte&0x04 != 0:
		sizeLength, size = 6, uint64(sizeByte&0x03)
	case sizeByte&0x02 != 0:
		sizeLength, size = 7, uint64(sizeByte&0x01)
	case sizeByte&0x01 != 0:
		sizeLength, size = 8, 0
	default:
		return 0, 0, errors.New("invalid EBML element size")
	}
	for i := 1; i < sizeLength; i++ {
		b, err := readByte(r)
		if err != nil {
			return 0, 0, err
		}
		size = (size << 8) | uint64(b)
	}
	if size == (uint64(1)<<(7*sizeLength))-1 {
		size = math.MaxUint64
	}
	return elementID, size, nil
}

func parseMKVInfo(r io.ReadSeeker, segmentOffset, segmentSize uint64, info *MKVInfo) error {
	infoOffset, infoSize, err := findEBMLElementInRange(r, segmentOffset, segmentSize, idInfo)
	if err != nil {
		return err
	}
	timecodeScale := uint64(1000000)
	if _, err := r.Seek(int64(infoOffset), io.SeekStart); err != nil {
		return err
	}
	infoEnd, err := mediaRangeEnd(r, infoOffset, infoSize)
	if err != nil {
		return err
	}
	for {
		elementID, size, err := readEBMLElementWithin(r, infoEnd)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch elementID {
		case idTimecodeScale:
			if size > 8 {
				return errors.New("invalid EBML integer size")
			}
			var data [8]byte
			if _, err := io.ReadFull(r, data[:size]); err != nil {
				return err
			}
			value := readUInt(data[:size])
			if value == 0 {
				return errors.New("zero MKV timecode scale")
			}
			timecodeScale = value
		case idDuration:
			if size != 0 && size != 4 && size != 8 {
				return errors.New("invalid EBML float size")
			}
			var data [8]byte
			if _, err := io.ReadFull(r, data[:size]); err != nil {
				return err
			}
			var duration float64
			switch size {
			case 4:
				duration = float64(math.Float32frombits(binary.BigEndian.Uint32(data[:4])))
			case 8:
				duration = math.Float64frombits(binary.BigEndian.Uint64(data[:]))
			}
			if duration < 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
				return errors.New("invalid MKV duration")
			}
			info.Duration = (duration * float64(timecodeScale)) / 1000000.0
		default:
			if _, err := r.Seek(int64(size), io.SeekCurrent); err != nil {
				return err
			}
		}
	}
	return nil
}

func parseMKVTracks(r io.ReadSeeker, segmentOffset, segmentSize uint64, info *MKVInfo) error {
	tracksOffset, tracksSize, err := findEBMLElementInRange(r, segmentOffset, segmentSize, idTracks)
	if err != nil {
		return err
	}
	if _, err := r.Seek(int64(tracksOffset), io.SeekStart); err != nil {
		return err
	}
	tracksEnd, err := mediaRangeEnd(r, tracksOffset, tracksSize)
	if err != nil {
		return err
	}
	for {
		elementID, size, err := readEBMLElementWithin(r, tracksEnd)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if elementID == idTrackEntry {
			entryStart, err := r.Seek(0, io.SeekCurrent)
			if err != nil {
				return err
			}
			if err := parseMKVTrackEntry(r, size, info); err != nil {
				return err
			}
			if info.Width > 0 {
				return nil
			}
			if _, err := r.Seek(entryStart+int64(size), io.SeekStart); err != nil {
				return err
			}
		} else {
			if _, err := r.Seek(int64(size), io.SeekCurrent); err != nil {
				return err
			}
		}
	}
	return nil
}

func parseMKVTrackEntry(r io.ReadSeeker, trackEntrySize uint64, info *MKVInfo) error {
	startPos, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}
	trackEnd, err := mediaRangeEnd(r, uint64(startPos), trackEntrySize)
	if err != nil {
		return err
	}
	isVideoTrack := false
	for {
		elementID, size, err := readEBMLElementWithin(r, trackEnd)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if elementID == idTrackType {
			if size > 8 {
				return errors.New("invalid EBML integer size")
			}
			var data [8]byte
			if _, err := io.ReadFull(r, data[:size]); err != nil {
				return err
			}
			trackType := readUInt(data[:size])
			if trackType == 1 {
				isVideoTrack = true
			}
		} else if elementID == idVideo && isVideoTrack {
			return parseMKVVideo(r, size, info)
		} else {
			if _, err := r.Seek(int64(size), io.SeekCurrent); err != nil {
				return err
			}
		}
	}
	return nil
}

func parseMKVVideo(r io.ReadSeeker, videoSize uint64, info *MKVInfo) error {
	startPos, err := r.Seek(0, io.SeekCurrent)
	if err != nil {
		return err
	}

	videoEnd, err := mediaRangeEnd(r, uint64(startPos), videoSize)
	if err != nil {
		return err
	}

	for {
		elementID, size, err := readEBMLElementWithin(r, videoEnd)
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		switch elementID {
		case idPixelWidth, idPixelHeight:
			if size > 8 {
				return errors.New("invalid EBML integer size")
			}
			var data [8]byte
			if _, err := io.ReadFull(r, data[:size]); err != nil {
				return err
			}
			value := readUInt(data[:size])
			if value > math.MaxUint32 {
				return errors.New("MKV dimension out of range")
			}
			if elementID == idPixelWidth {
				info.Width = uint32(value)
			} else {
				info.Height = uint32(value)
			}
		default:
			// Skip unknown elements
			if _, err := r.Seek(int64(size), io.SeekCurrent); err != nil {
				return err
			}
		}
	}

	return nil
}

func readByte(r io.Reader) (byte, error) {
	buf := make([]byte, 1)
	if _, err := io.ReadFull(r, buf); err != nil {
		return 0, err
	}
	return buf[0], nil
}

func readUInt(data []byte) uint64 {
	var result uint64
	for _, b := range data {
		result = (result << 8) | uint64(b)
	}
	return result
}

func ParseM4A(filename string) (*AudioInfo, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	mp4Info, err := parseMP4Internal(f)
	if err != nil {
		return nil, err
	}

	audioInfo := &AudioInfo{
		Duration: mp4Info.Duration,
	}

	moovBox, err := findBox(f, "moov")
	if err == nil {
		trakBox, err := findBoxInBox(f, moovBox, "trak")
		if err == nil {
			mdiaBox, err := findBoxInBox(f, trakBox, "mdia")
			if err == nil {
				mdhdBox, err := findBoxInBox(f, mdiaBox, "mdhd")
				if err == nil {
					parseMdhd(f, mdhdBox, audioInfo)
				}
			}
		}
	}

	return audioInfo, nil
}

func parseMP4Internal(f *os.File) (*MP4Info, error) {
	info := &MP4Info{}

	moovBox, err := findBox(f, "moov")
	if err != nil {
		return nil, fmt.Errorf("moov box not found: %w", err)
	}

	mvhdBox, err := findBoxInBox(f, moovBox, "mvhd")
	if err == nil {
		if err := parseMvhd(f, mvhdBox, info); err != nil {
			return nil, fmt.Errorf("failed to parse mvhd: %w", err)
		}
	} else if !errors.Is(err, errBoxNotFound) {
		return nil, err
	}

	if info.Timescale > 0 {
		info.Duration = (info.Duration * 1000) / int64(info.Timescale)
	}

	return info, nil
}

func parseMdhd(r io.ReadSeeker, box *boxInfo, info *AudioInfo) error {
	if box.headerSize < 8 || box.headerSize > box.size {
		return errors.New("invalid box header size")
	}
	if _, err := r.Seek(int64(box.offset+box.headerSize), io.SeekStart); err != nil {
		return err
	}
	payload := io.LimitReader(r, int64(box.size-box.headerSize))

	versionFlags := make([]byte, 4)
	if _, err := io.ReadFull(payload, versionFlags); err != nil {
		return err
	}

	version := versionFlags[0]
	var skipBytes int
	if version == 0 {
		skipBytes = 12
	} else {
		skipBytes = 20
	}

	skip := make([]byte, skipBytes)
	if _, err := io.ReadFull(payload, skip); err != nil {
		return err
	}

	sampleRateBuf := make([]byte, 4)
	if _, err := io.ReadFull(payload, sampleRateBuf); err != nil {
		return err
	}
	info.SampleRate = binary.BigEndian.Uint32(sampleRateBuf)

	return nil
}

var mp3Bitrates = [5][16]int{
	{0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448, 0},
	{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384, 0},
	{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0},
	{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256, 0},
	{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0},
}

var mp3Samplerates = [3][3]int{
	{44100, 48000, 32000},
	{22050, 24000, 16000},
	{11025, 12000, 8000},
}

func ParseMP3(filename string) (*AudioInfo, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info := &AudioInfo{}

	id3Size := skipID3v2(f)
	if _, err := f.Seek(int64(id3Size), io.SeekStart); err != nil {
		return nil, err
	}

	header := make([]byte, 4)
	frameCount := 0
	totalBitrate := uint32(0)
	var fileSize int64

	stat, err := f.Stat()
	if err == nil {
		fileSize = stat.Size()
	}

	for frameCount < 100 {
		if _, err := io.ReadFull(f, header); err != nil {
			break
		}

		if header[0] != 0xFF || (header[1]&0xE0) != 0xE0 {
			if _, err := f.Seek(-3, io.SeekCurrent); err != nil {
				break
			}
			continue
		}

		version := (header[1] >> 3) & 0x03
		layer := (header[1] >> 1) & 0x03
		bitrateIndex := (header[2] >> 4) & 0x0F
		samplerateIndex := (header[2] >> 2) & 0x03
		padding := (header[2] >> 1) & 0x01

		if version == 1 || layer == 0 || bitrateIndex == 0 || bitrateIndex == 15 || samplerateIndex == 3 {
			if _, err := f.Seek(-3, io.SeekCurrent); err != nil {
				break
			}
			continue
		}

		var bitrateTable int
		if version == 3 {
			switch layer {
			case 3:
				bitrateTable = 0
			case 2:
				bitrateTable = 1
			default:
				bitrateTable = 2
			}
		} else {
			if layer == 3 {
				bitrateTable = 3
			} else {
				bitrateTable = 4
			}
		}

		bitrate := mp3Bitrates[bitrateTable][bitrateIndex]

		var samplerateTable int
		switch version {
		case 3:
			samplerateTable = 0
		case 2:
			samplerateTable = 1
		default:
			samplerateTable = 2
		}

		samplerate := mp3Samplerates[samplerateTable][samplerateIndex]

		if frameCount == 0 {
			info.Bitrate = uint32(bitrate)
			info.SampleRate = uint32(samplerate)
			if (header[3]>>6)&0x03 == 3 {
				info.Channels = 1
			} else {
				info.Channels = 2
			}
		}

		totalBitrate += uint32(bitrate)
		frameCount++

		var frameSize int
		if layer == 3 {
			frameSize = (144000*bitrate)/samplerate + int(padding)
		} else {
			frameSize = (144000*bitrate)/samplerate + int(padding)
		}

		if _, err := f.Seek(int64(frameSize-4), io.SeekCurrent); err != nil {
			break
		}
	}

	if frameCount > 0 {
		avgBitrate := totalBitrate / uint32(frameCount)
		if fileSize > 0 && avgBitrate > 0 {
			audioBytesSize := fileSize - int64(id3Size)
			info.Duration = (audioBytesSize * 8 * 1000) / (int64(avgBitrate) * 1000)
		}
	}

	return info, nil
}

func skipID3v2(r io.ReadSeeker) int {
	header := make([]byte, 10)
	if _, err := io.ReadFull(r, header); err != nil {
		return 0
	}

	if string(header[0:3]) != "ID3" {
		r.Seek(0, io.SeekStart)
		return 0
	}

	size := int(header[6])<<21 | int(header[7])<<14 | int(header[8])<<7 | int(header[9])
	return size + 10
}

func ParseWAV(filename string) (*AudioInfo, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info := &AudioInfo{}

	riffHeader := make([]byte, 12)
	if _, err := io.ReadFull(f, riffHeader); err != nil {
		return nil, err
	}

	if string(riffHeader[0:4]) != "RIFF" || string(riffHeader[8:12]) != "WAVE" {
		return nil, errors.New("not a valid WAV file")
	}

	for {
		chunkHeader := make([]byte, 8)
		if _, err := io.ReadFull(f, chunkHeader); err != nil {
			break
		}

		chunkID := string(chunkHeader[0:4])
		chunkSize := binary.LittleEndian.Uint32(chunkHeader[4:8])

		if chunkID == "fmt " {
			fmtData := make([]byte, chunkSize)
			if _, err := io.ReadFull(f, fmtData); err != nil {
				return nil, err
			}

			if len(fmtData) >= 16 {
				info.Channels = uint32(binary.LittleEndian.Uint16(fmtData[2:4]))
				info.SampleRate = binary.LittleEndian.Uint32(fmtData[4:8])
				byteRate := binary.LittleEndian.Uint32(fmtData[8:12])
				info.Bitrate = (byteRate * 8) / 1000
			}
		} else if chunkID == "data" {
			byteRate := (info.SampleRate * info.Channels * info.Bitrate) / 8
			if byteRate > 0 {
				info.Duration = int64(chunkSize) * 1000 / int64(byteRate)
			}
			break
		} else {
			if _, err := f.Seek(int64(chunkSize), io.SeekCurrent); err != nil {
				break
			}
		}
	}

	return info, nil
}

func ParseFLAC(filename string) (*AudioInfo, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	info := &AudioInfo{}

	header := make([]byte, 4)
	if _, err := io.ReadFull(f, header); err != nil {
		return nil, err
	}

	if string(header) != "fLaC" {
		return nil, errors.New("not a valid FLAC file")
	}

	for {
		blockHeader := make([]byte, 4)
		if _, err := io.ReadFull(f, blockHeader); err != nil {
			break
		}

		isLast := (blockHeader[0] & 0x80) != 0
		blockType := blockHeader[0] & 0x7F
		blockSize := int(blockHeader[1])<<16 | int(blockHeader[2])<<8 | int(blockHeader[3])

		if blockType == 0 {
			streamInfo := make([]byte, blockSize)
			if _, err := io.ReadFull(f, streamInfo); err != nil {
				return nil, err
			}

			if len(streamInfo) >= 18 {
				info.SampleRate = (uint32(streamInfo[10])<<12 | uint32(streamInfo[11])<<4 | uint32(streamInfo[12])>>4)
				info.Channels = ((uint32(streamInfo[12]) >> 1) & 0x07) + 1
				bitsPerSample := ((uint32(streamInfo[12]) & 0x01) << 4) | (uint32(streamInfo[13]) >> 4)

				totalSamples := uint64(streamInfo[13]&0x0F)<<32 |
					uint64(streamInfo[14])<<24 |
					uint64(streamInfo[15])<<16 |
					uint64(streamInfo[16])<<8 |
					uint64(streamInfo[17])

				if info.SampleRate > 0 {
					info.Duration = int64(totalSamples) * 1000 / int64(info.SampleRate)
					info.Bitrate = uint32((bitsPerSample * info.Channels * info.SampleRate) / 1000)
				}
			}
			break
		}

		if isLast {
			break
		}

		if _, err := f.Seek(int64(blockSize), io.SeekCurrent); err != nil {
			break
		}
	}

	return info, nil
}

func ParseWebM(filename string) (*MKVInfo, error) {
	return ParseMKV(filename)
}
