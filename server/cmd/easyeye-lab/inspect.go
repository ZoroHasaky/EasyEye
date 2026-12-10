package main

import (
	"fmt"
	"os"

	"github.com/Eyevinn/mp4ff/mp4"

	"easyeye/internal/recording"
)

// inspect 打印录像文件前几个 moof 的样本标志和时间，用于排查关键帧识别和时间戳问题。
func inspect(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: easyeye-lab inspect <file.mp4>")
	}
	fh, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer fh.Close()
	f, err := mp4.DecodeFile(fh, mp4.WithDecodeMode(mp4.DecModeLazyMdat))
	if err != nil {
		return err
	}
	if f.Moov != nil && f.Moov.Mvex != nil {
		for _, t := range f.Moov.Mvex.Trexs {
			fmt.Printf("trex track %d default flags %08x dur %d\n", t.TrackID, t.DefaultSampleFlags, t.DefaultSampleDuration)
		}
	}
	n := 0
	for _, seg := range f.Segments {
		for _, frag := range seg.Fragments {
			for _, traf := range frag.Moof.Trafs {
				tfhd := traf.Tfhd
				fmt.Printf("moof %d track %d tfhd flags %06x default flags %08x tfdt %d\n", n, tfhd.TrackID, tfhd.Flags, tfhd.DefaultSampleFlags, traf.Tfdt.BaseMediaDecodeTime())
				for _, trun := range traf.Truns {
					first, hasFirst := trun.FirstSampleFlags()
					fmt.Printf("  trun flags %06x samples %d first flags %08x (%v)\n", trun.Flags, trun.SampleCount(), first, hasFirst)
					for i, s := range trun.Samples {
						if i < 3 {
							fmt.Printf("    sample %d flags %08x dur %d size %d\n", i, s.Flags, s.Dur, s.Size)
						}
					}
				}
			}
			n++
			if n >= 3 {
				break
			}
		}
		if n >= 3 {
			break
		}
	}
	rf, err := recording.ParseFile(args[0])
	if err != nil {
		return err
	}
	for _, t := range rf.Tracks {
		var first, last uint64
		var cnt int
		for _, p := range rf.Parts {
			for _, s := range p.Samples {
				if s.Track != t.ID {
					continue
				}
				if cnt == 0 {
					first = s.DTS
				}
				last = s.DTS + uint64(s.Duration)
				cnt++
			}
		}
		fmt.Printf("track %d %s %s timescale %d samples %d dts %.3f..%.3f s\n", t.ID, t.Kind, t.Codec, t.Timescale, cnt,
			float64(first)/float64(t.Timescale), float64(last)/float64(t.Timescale))
	}
	return nil
}
