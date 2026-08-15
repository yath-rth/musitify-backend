package org.yatharth.musitify.service;

import lombok.AllArgsConstructor;
import org.springframework.stereotype.Service;
import org.yatharth.musitify.data.entity.Song;
import org.yatharth.musitify.data.repository.SongRepository;
import org.yatharth.musitify.model.SyncLibraryPayload;
import org.yatharth.musitify.util.SongNormalizer;

import java.util.List;

@Service
@AllArgsConstructor
public class SyncService {

    private SongRepository songRepo;

    public void syncLibrary(SyncLibraryPayload payload) {

        List<Song> songs = payload.getSongs()
                .stream()
                .map(
                        msong -> Song.builder()
                                .id(msong.getId())
                                .title(msong.getTitle())
                                .artist(msong.getArtist())
                                .url(msong.getUrl())
                                .added_on(System.currentTimeMillis())
                                .build()
                )
                .toList();

        List<SongNormalizer.NormalizedSong> normalizedSongs = songs.stream()
                .map(song -> SongNormalizer.normalize(song.getTitle()))
                .toList();

        songRepo.saveAll(songs);
    }

}
