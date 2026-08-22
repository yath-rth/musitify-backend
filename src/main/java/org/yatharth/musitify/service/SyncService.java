package org.yatharth.musitify.service;

import lombok.AllArgsConstructor;
import lombok.extern.slf4j.Slf4j;
import org.springframework.http.HttpStatus;
import org.springframework.http.ResponseEntity;
import org.springframework.stereotype.Service;
import org.yatharth.musitify.data.entity.Playlist;
import org.yatharth.musitify.data.entity.Playlist_Song;
import org.yatharth.musitify.data.entity.Song;
import org.yatharth.musitify.data.entity.User_Song;
import org.yatharth.musitify.data.repository.PlaylistRepository;
import org.yatharth.musitify.data.repository.PlaylistSongRepository;
import org.yatharth.musitify.data.repository.SongRepository;
import org.yatharth.musitify.data.repository.UserSongRepository;
import org.yatharth.musitify.model.MPlaylist;
import org.yatharth.musitify.model.MPlaylist_Song;
import org.yatharth.musitify.model.MSong;
import org.yatharth.musitify.model.payload.FetchLibraryPayload;
import org.yatharth.musitify.model.payload.SyncLibraryPayload;
import org.yatharth.musitify.util.SongNormalizer;

import java.util.List;
import java.util.Map;
import java.util.stream.Collectors;

@Service
@AllArgsConstructor
@Slf4j
public class SyncService {

    private SongRepository songRepo;
    private PlaylistRepository playlistRepo;
    private PlaylistSongRepository playlistSongRepo;
    private UserSongRepository userSongRepo;

    public void syncLibrary(SyncLibraryPayload payload, String user_id) {
        if (payload.getSongs() != null) {
            List<Song> songs = payload.getSongs().stream().map(msong -> Song.builder().id(msong.getId()).title(
                    msong.getTitle()).artist(msong.getArtist()).url(msong.getUrl()).addedOn(System.currentTimeMillis()).build()).toList();

            List<SongNormalizer.NormalizedSong> normalizedSongs = songs.stream().map(song -> SongNormalizer.normalize(
                    song.getTitle())).toList();

            songRepo.saveAll(songs);


            List<User_Song> userSongs = payload.getSongs().stream().map(mus -> User_Song.builder().songId(
                    mus.getId()).userId(user_id).addedOn(mus.getDownloaded_at()).build()).toList();

            userSongRepo.saveAll(userSongs);
        }

        if (payload.getPlaylists() != null) {
            List<Playlist> playlists = payload.getPlaylists().stream().map(mplaylist -> Playlist.builder().id(
                    mplaylist.getId()).userId(user_id).playlistName(mplaylist.getName()).createdOn(
                    mplaylist.getCreated_on()).build()).toList();

            playlistRepo.saveAll(playlists);
        }

        if (payload.getPlaylist_songs() != null) {
            List<Playlist_Song> playlistSongs = payload.getPlaylist_songs().stream().map(mps -> Playlist_Song.builder().playlistId(
                    mps.getPlaylist_id()).songId(mps.getSong_id()).position(mps.getPosition()).addedOn(
                    mps.getAdded_on()).build()).toList();

            playlistSongRepo.saveAll(playlistSongs);
        }
    }

    public ResponseEntity<?> fetchLibrary(String user_id) {
        if (user_id == null || user_id.isBlank()) {
            return ResponseEntity.badRequest().body("User ID cannot be null or empty");
        }

        try {
            Map<String, User_Song> likedSongsIds = userSongRepo.findAllByUserId(user_id).stream().collect(
                    Collectors.toMap(
                            User_Song::getSongId,
                            user_song -> user_song,
                            (existing, replacement) -> existing
                    ));

            List<String> songIds = likedSongsIds.keySet().stream().toList();

            List<MSong> likedSongs = songIds.isEmpty() ? List.of() : songRepo.getSongsByIdIn(songIds).stream().map(
                    song -> MSong.builder().id(song.getId()).title(song.getTitle()).url(song.getUrl()).artist(
                            song.getArtist()).downloaded_at(likedSongsIds.containsKey(song.getId()) ? likedSongsIds.get(
                            song.getId()).getAddedOn() : 0).build()).toList();

            List<MPlaylist> playlists = playlistRepo.getPlaylistsByUserId(user_id).stream().map(
                    playlist -> MPlaylist.builder().name(playlist.getPlaylistName()).id(playlist.getId()).created_on(
                            playlist.getCreatedOn()).build()).toList();
            List<String> playlistIds = playlists.stream().map(MPlaylist::getId).toList();

            List<MPlaylist_Song> playlist_songs = playlistIds.isEmpty() ? List.of() : playlistSongRepo.getPlaylistSongsByPlaylistIdIsIn(
                    playlistIds).stream().map(playlistSong -> MPlaylist_Song.builder().playlist_id(
                    playlistSong.getPlaylistId()).song_id(playlistSong.getSongId()).position(
                    playlistSong.getPosition()).added_on(playlistSong.getAddedOn()).build()).toList();

            FetchLibraryPayload payload = FetchLibraryPayload.builder().likedSongs(likedSongs).playlist_songs(
                    playlist_songs).playlists(playlists).build();

            return ResponseEntity.ok(payload);
        } catch (Exception e) {
            log.error("Error while fetching library for user id: {}", user_id, e);
            return ResponseEntity.status(HttpStatus.INTERNAL_SERVER_ERROR).body(
                    "Error while fetching library");
        }
    }
}
