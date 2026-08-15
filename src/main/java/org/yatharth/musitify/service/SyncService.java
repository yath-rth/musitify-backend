package org.yatharth.musitify.service;

import lombok.AllArgsConstructor;
import org.springframework.stereotype.Service;
import org.yatharth.musitify.data.entity.Playlist;
import org.yatharth.musitify.data.entity.Playlist_Song;
import org.yatharth.musitify.data.entity.Song;
import org.yatharth.musitify.data.entity.User_Song;
import org.yatharth.musitify.data.repository.PlaylistRepository;
import org.yatharth.musitify.data.repository.PlaylistSongRepository;
import org.yatharth.musitify.data.repository.SongRepository;
import org.yatharth.musitify.data.repository.UserSongRepository;
import org.yatharth.musitify.model.SyncLibraryPayload;
import org.yatharth.musitify.util.SongNormalizer;

import java.util.List;

@Service
@AllArgsConstructor
public class SyncService {

    private SongRepository songRepo;
    private PlaylistRepository playlistRepo;
    private PlaylistSongRepository playlistSongRepo;
    private UserSongRepository userSongRepo;

    public void syncLibrary(SyncLibraryPayload payload) {

        System.out.println(payload.toString());

        if (payload.getSongs() != null) {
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

        if (payload.getPlaylists() != null) {
            List<Playlist> playlists = payload.getPlaylists()
                    .stream()
                    .map(
                            mplaylist -> Playlist.builder()
                                    .id(mplaylist.getId())
                                    .user_id(mplaylist.getUser_id())
                                    .playlist_name(mplaylist.getName())
                                    .created_on(mplaylist.getCreated_on())
                                    .build()
                    )
                    .toList();

            playlistRepo.saveAll(playlists);
        }

        if (payload.getPlaylist_songs() != null) {
            List<Playlist_Song> playlistSongs = payload.getPlaylist_songs().stream()
                    .map(
                            mps -> Playlist_Song.builder()
                                    .playlist_id(mps.getPlaylist_id())
                                    .song_id(mps.getSong_id())
                                    .added_on(mps.getAdded_on())
                                    .build()
                    )
                    .toList();

            playlistSongRepo.saveAll(playlistSongs);
        }

        if (payload.getLiked_songs() != null) {
            List<User_Song> userSongs = payload.getLiked_songs().stream()
                    .map(
                            mus -> User_Song.builder()
                                    .song_id(mus.getSong_id())
                                    .user_id(mus.getUser_id())
                                    .added_on(mus.getLiked_on())
                                    .build()
                    )
                    .toList();

            userSongRepo.saveAll(userSongs);
        }
    }

}
